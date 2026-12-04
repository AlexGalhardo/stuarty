//! Byte-for-byte parity tests proving `desktop/native` produces identical pixels
//! to `stuarty-renderer` (`engine/export`) on the same frame plans (`skills/renderer-parity/`).

use std::time::Instant;

use stuarty_renderer::{
    compose::{Layer, LayerExt, Source, Target, compose, frame_fill, premultiply},
    host::{Limits, Renderer},
    image::Image,
    plan::decode,
};

use super::frame::NativeRenderer;

fn make_gradient_texture(w: usize, h: usize) -> Vec<u8> {
    let mut straight = vec![0u8; w * h * 4];
    for y in 0..h {
        for x in 0..w {
            let i = (y * w + x) * 4;
            straight[i] = ((x * 255) / w.max(1)) as u8;
            straight[i + 1] = ((y * 255) / h.max(1)) as u8;
            straight[i + 2] = (((x + y) * 127) / (w + h).max(1)) as u8;
            straight[i + 3] = 220;
        }
    }
    premultiply(&straight, w, h).pix
}

#[test]
fn parity_native_preview_matches_renderer_compose_byte_for_byte() {
    let (w, h) = (160, 90);
    let tex = make_gradient_texture(64, 64);

    let plan = format!(
        r##"{{"version":1,"output":{{"width":{w},"height":{h},"scale":1}},"plan":{{"frame":12,"width":{w},"height":{h},"background":"#1b1c24","transparent":false,"layers":[{{"item":"clip-1","kind":"media","cx":80,"cy":45,"w":96,"h":54,"rotation":15,"opacity":0.85,"blend":"normal"}}]}}}}"##
    );

    // 1. Native desktop path (`NativeRenderer`).
    let mut native = NativeRenderer::new(Limits::default());
    native.put_texture("clip-1", 64, 64, &tex, false).unwrap();
    let native_rgba = native.render_rgba(plan.as_bytes(), w, h).unwrap();

    // 2. Reference export compositor path (`stuarty_renderer::host::Renderer` + `compose`).
    let mut reference = Renderer::new(Limits::default());
    reference
        .put_texture("clip-1", 64, 64, &tex, false)
        .unwrap();
    let mut reference_rgba = vec![0u8; w * h * 4];
    reference
        .render(plan.as_bytes(), &mut reference_rgba)
        .unwrap();

    assert_eq!(native_rgba, reference_rgba);

    // 3. Direct low-level `compose` check against decoded plan.
    let decoded = decode(plan.as_bytes()).unwrap();
    let img = Image {
        pix: tex,
        w: 64,
        h: 64,
        opaque: false,
    };
    let spec = &decoded.layers[0];
    let layers = [Layer {
        source: Source::Media(&img),
        cx: spec.cx,
        cy: spec.cy,
        w: spec.w,
        h: spec.h,
        rotation: spec.rotation,
        opacity: spec.opacity,
        color_matrix: spec.color_matrix,
        filter: spec.filter,
        grade: spec.grade.clone(),
        lut: None,
        blur: spec.blur,
        chroma_key: spec.chroma_key.clone(),
        blend: spec.blend,
        mask: spec.mask,
        flip_x: spec.flip_x,
        flip_y: spec.flip_y,
        effects: spec.effects.clone(),
        transition: spec.transition,
        frame: decoded.frame,
        shadow: spec.shadow.clone(),
        outline: spec.outline.clone(),
        ext: LayerExt {
            tone: spec.tone.clone(),
            filters: spec.filters.clone(),
            clip: None,
            stencil: spec.stencil,
        },
    }];
    let mut direct_rgba = vec![0u8; w * h * 4];
    let mut target = Target {
        pix: &mut direct_rgba,
        width: w,
        height: h,
        rows: 0..h,
        cols: 0..w,
    };
    compose(
        &mut target,
        frame_fill(&decoded.background, decoded.transparent),
        &layers,
        decoded.output.scale,
    );
    assert_eq!(native_rgba, direct_rgba);
}

#[test]
fn parity_paused_scrub_compose_stays_well_under_100ms_budget() {
    let (w, h) = (640, 360);
    let tex = make_gradient_texture(320, 180);
    let mut native = NativeRenderer::new(Limits::default());
    native
        .put_texture("clip-hd", 320, 180, &tex, false)
        .unwrap();

    let mut samples_ms = Vec::with_capacity(15);
    for frame in 0..15u64 {
        let plan = format!(
            r##"{{"version":1,"output":{{"width":{w},"height":{h},"scale":1}},"plan":{{"frame":{frame},"width":{w},"height":{h},"background":"#15161c","transparent":false,"layers":[{{"item":"clip-hd","kind":"media","cx":320,"cy":180,"w":640,"h":360,"rotation":0,"opacity":1,"blend":"normal"}}]}}}}"##
        );
        let start = Instant::now();
        let rgba = native.render_rgba(plan.as_bytes(), w, h).unwrap();
        let elapsed_ms = start.elapsed().as_secs_f64() * 1000.0;
        assert_eq!(rgba.len(), w * h * 4);
        samples_ms.push(elapsed_ms);
    }
    samples_ms.sort_by(|a, b| a.total_cmp(b));
    let p50 = samples_ms[samples_ms.len() / 2];
    let p95 = samples_ms[(samples_ms.len() * 95 / 100).min(samples_ms.len() - 1)];
    println!(
        "native_scrub_640x360: p50={p50:.2}ms p95={p95:.2}ms (n={})",
        samples_ms.len()
    );
    assert!(p95 < 100.0, "p95 scrub render {p95:.2} ms exceeded 100 ms");
}
