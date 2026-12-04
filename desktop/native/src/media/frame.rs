//! Native `stuarty-renderer` frame presentation and bounded scrub scheduler.

use std::{
    collections::VecDeque,
    sync::{
        Arc,
        atomic::{AtomicU64, Ordering},
    },
};

use slint::{Image, Rgba8Pixel, SharedPixelBuffer};
use stuarty_renderer::{
    error::Error as RendererError,
    host::{BitmapMetrics, Limits, Renderer},
    rasterhost::TextHost,
};

pub const DEFAULT_PREFETCH_CAPACITY: usize = 16;

/// Wraps the single Stuarty pixel renderer (`stuarty-renderer`) natively in Rust
/// with zero WASM overhead and uploads premultiplied RGBA8 frames directly to Slint.
pub struct NativeRenderer {
    renderer: Renderer,
    text_host: TextHost,
}

impl Default for NativeRenderer {
    fn default() -> Self {
        Self::new(Limits::default())
    }
}

impl NativeRenderer {
    pub fn new(limits: Limits) -> Self {
        Self {
            renderer: Renderer::new(limits),
            text_host: TextHost::new(),
        }
    }

    pub fn put_texture(
        &mut self,
        id: &str,
        width: usize,
        height: usize,
        rgba_premul: &[u8],
        opaque: bool,
    ) -> Result<(), RendererError> {
        self.renderer
            .put_texture(id, width, height, rgba_premul, opaque)
    }

    pub fn put_bitmap(
        &mut self,
        key: &str,
        width: usize,
        height: usize,
        rgba_premul: &[u8],
        metrics: BitmapMetrics,
    ) -> Result<(), RendererError> {
        self.renderer
            .put_bitmap(key, width, height, rgba_premul, metrics)
    }

    pub fn rasterize_text(&mut self, request: &[u8]) -> Result<&[u8], RendererError> {
        self.text_host.run(request)?;
        Ok(self.text_host.result())
    }

    /// Composes a `core/plan` JSON render input into premultiplied RGBA8 pixels.
    pub fn render_rgba(
        &self,
        plan_json: &[u8],
        width: usize,
        height: usize,
    ) -> Result<Vec<u8>, RendererError> {
        let mut out = vec![0u8; width.saturating_mul(height).saturating_mul(4)];
        self.renderer.render(plan_json, &mut out)?;
        Ok(out)
    }

    /// Composes a `core/plan` JSON render input directly into a Slint `Image`.
    pub fn render_slint_image(
        &self,
        plan_json: &[u8],
        width: u32,
        height: u32,
    ) -> Result<Image, RendererError> {
        let rgba = self.render_rgba(plan_json, width as usize, height as usize)?;
        let buffer = SharedPixelBuffer::<Rgba8Pixel>::clone_from_slice(&rgba, width, height);
        Ok(Image::from_rgba8_premultiplied(buffer))
    }
}

/// Atomic generation token that cancels stale frame decodes/renders immediately on scrub.
#[derive(Clone, Default)]
pub struct ScrubCanceller {
    generation: Arc<AtomicU64>,
}

impl ScrubCanceller {
    pub fn new() -> Self {
        Self {
            generation: Arc::new(AtomicU64::new(1)),
        }
    }

    pub fn begin_scrub(&self) -> u64 {
        self.generation.fetch_add(1, Ordering::SeqCst) + 1
    }

    pub fn current(&self) -> u64 {
        self.generation.load(Ordering::SeqCst)
    }

    pub fn is_stale(&self, token: u64) -> bool {
        self.current() != token
    }
}

/// One composed frame stored inside the bounded prefetch ring buffer.
#[derive(Clone)]
pub struct CachedFrame {
    pub frame_index: u64,
    pub generation: u64,
    pub width: u32,
    pub height: u32,
    pub rgba: Vec<u8>,
}

impl CachedFrame {
    pub fn to_slint_image(&self) -> Image {
        let buffer =
            SharedPixelBuffer::<Rgba8Pixel>::clone_from_slice(&self.rgba, self.width, self.height);
        Image::from_rgba8_premultiplied(buffer)
    }
}

/// Bounded ring buffer of prefetched frames with generation-aware stale rejection.
pub struct FrameScheduler {
    capacity: usize,
    canceller: ScrubCanceller,
    ring: VecDeque<CachedFrame>,
}

impl FrameScheduler {
    pub fn new(capacity: usize) -> Self {
        let bounded = capacity.clamp(1, 32);
        Self {
            capacity: bounded,
            canceller: ScrubCanceller::new(),
            ring: VecDeque::with_capacity(bounded),
        }
    }

    pub fn canceller(&self) -> ScrubCanceller {
        self.canceller.clone()
    }

    /// Starts a new scrub/seek epoch, immediately invalidating older prefetched frames.
    pub fn seek(&mut self) -> u64 {
        let generation = self.canceller.begin_scrub();
        self.ring.clear();
        generation
    }

    /// Commits a composed frame only if its scrub generation is still current.
    /// Returns `false` when the frame was cancelled by a newer scrub.
    pub fn push_if_current(&mut self, frame: CachedFrame) -> bool {
        if self.canceller.is_stale(frame.generation) {
            return false;
        }
        if let Some(pos) = self
            .ring
            .iter()
            .position(|existing| existing.frame_index == frame.frame_index)
        {
            self.ring.remove(pos);
        }
        if self.ring.len() == self.capacity {
            self.ring.pop_front();
        }
        self.ring.push_back(frame);
        true
    }

    pub fn get(&self, frame_index: u64) -> Option<&CachedFrame> {
        let current = self.canceller.current();
        self.ring
            .iter()
            .find(|f| f.frame_index == frame_index && f.generation == current)
    }

    pub fn len(&self) -> usize {
        self.ring.len()
    }

    pub fn is_empty(&self) -> bool {
        self.ring.is_empty()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn solid_plan(width: u32, height: u32, bg: &str) -> Vec<u8> {
        format!(
            r##"{{"version":1,"output":{{"width":{width},"height":{height},"scale":1}},"plan":{{"frame":0,"width":{width},"height":{height},"background":"{bg}","transparent":false,"layers":[]}}}}"##
        )
        .into_bytes()
    }

    #[test]
    fn frame_native_renderer_composes_directly_into_slint_image() {
        i_slint_backend_testing::init_no_event_loop();
        let renderer = NativeRenderer::default();
        let plan = solid_plan(32, 18, "#15161c");
        let rgba = renderer.render_rgba(&plan, 32, 18).unwrap();
        assert_eq!(rgba.len(), 32 * 18 * 4);
        assert_eq!(&rgba[0..4], &[0x15, 0x16, 0x1c, 0xff]);

        let img = renderer.render_slint_image(&plan, 32, 18).unwrap();
        assert_eq!(img.size().width, 32);
        assert_eq!(img.size().height, 18);
    }

    #[test]
    fn frame_scheduler_cancels_stale_scrub_frames_and_bounds_ring() {
        let mut scheduler = FrameScheduler::new(3);
        let gen1 = scheduler.seek();
        assert!(scheduler.push_if_current(CachedFrame {
            frame_index: 10,
            generation: gen1,
            width: 4,
            height: 4,
            rgba: vec![0; 64],
        }));
        assert_eq!(scheduler.len(), 1);

        // Rapid scrub invalidates gen1 immediately.
        let gen2 = scheduler.seek();
        assert!(scheduler.is_empty());
        assert!(!scheduler.push_if_current(CachedFrame {
            frame_index: 11,
            generation: gen1,
            width: 4,
            height: 4,
            rgba: vec![0; 64],
        }));

        for idx in 0..5u64 {
            assert!(scheduler.push_if_current(CachedFrame {
                frame_index: idx,
                generation: gen2,
                width: 4,
                height: 4,
                rgba: vec![idx as u8; 64],
            }));
        }
        assert_eq!(scheduler.len(), 3);
        assert!(scheduler.get(0).is_none());
        assert!(scheduler.get(4).is_some());
    }
}
