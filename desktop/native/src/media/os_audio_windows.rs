//! Isolated Windows native audio boundary (`winmm.dll`) with zero external crates.
//! Every `unsafe` block is confined to direct Win32 `waveOut*` / `waveIn*` FFI calls
//! and documented with a `// SAFETY:` invariant (`.agents/rules/rust.md` rule 4).

#![cfg(windows)]

use std::{ffi::c_void, mem::size_of, ptr::null_mut};

use super::{
    audio::{AudioFormat, AudioSink},
    mic::MicSource,
};

const WAVE_MAPPER: u32 = u32::MAX;
const WAVE_FORMAT_PCM: u16 = 1;
const TIME_SAMPLES: u32 = 0x0002;
const WHDR_DONE: u32 = 0x0000_0001;

#[repr(C)]
struct WaveFormatEx {
    w_format_tag: u16,
    n_channels: u16,
    n_samples_per_sec: u32,
    n_avg_bytes_per_sec: u32,
    n_block_align: u16,
    w_bits_per_sample: u16,
    cb_size: u16,
}

#[repr(C)]
struct WaveHdr {
    lp_data: *mut u8,
    dw_buffer_length: u32,
    dw_bytes_recorded: u32,
    dw_user: usize,
    dw_flags: u32,
    dw_loops: u32,
    lp_next: *mut WaveHdr,
    reserved: usize,
}

#[repr(C)]
struct MmTime {
    w_type: u32,
    u_sample: u32,
    _pad: [u32; 2],
}

#[link(name = "winmm")]
unsafe extern "system" {
    fn waveOutOpen(
        phwo: *mut *mut c_void,
        u_device_id: u32,
        pwfx: *const WaveFormatEx,
        dw_callback: usize,
        dw_instance: usize,
        fdw_open: u32,
    ) -> u32;
    fn waveOutPrepareHeader(hwo: *mut c_void, pwh: *mut WaveHdr, cbwh: u32) -> u32;
    fn waveOutUnprepareHeader(hwo: *mut c_void, pwh: *mut WaveHdr, cbwh: u32) -> u32;
    fn waveOutWrite(hwo: *mut c_void, pwh: *mut WaveHdr, cbwh: u32) -> u32;
    fn waveOutGetPosition(hwo: *mut c_void, pmmt: *mut MmTime, cbmmt: u32) -> u32;
    fn waveOutReset(hwo: *mut c_void) -> u32;
    fn waveOutClose(hwo: *mut c_void) -> u32;

    fn waveInOpen(
        phwi: *mut *mut c_void,
        u_device_id: u32,
        pwfx: *const WaveFormatEx,
        dw_callback: usize,
        dw_instance: usize,
        fdw_open: u32,
    ) -> u32;
    fn waveInPrepareHeader(hwi: *mut c_void, pwh: *mut WaveHdr, cbwh: u32) -> u32;
    fn waveInUnprepareHeader(hwi: *mut c_void, pwh: *mut WaveHdr, cbwh: u32) -> u32;
    fn waveInAddBuffer(hwi: *mut c_void, pwh: *mut WaveHdr, cbwh: u32) -> u32;
    fn waveInStart(hwi: *mut c_void) -> u32;
    fn waveInReset(hwi: *mut c_void) -> u32;
    fn waveInClose(hwi: *mut c_void) -> u32;
}

fn pcm_format(fmt: AudioFormat) -> WaveFormatEx {
    let block_align = fmt.channels * 2;
    WaveFormatEx {
        w_format_tag: WAVE_FORMAT_PCM,
        n_channels: fmt.channels,
        n_samples_per_sec: fmt.sample_rate,
        n_avg_bytes_per_sec: fmt.sample_rate * u32::from(block_align),
        n_block_align: block_align,
        w_bits_per_sample: 16,
        cb_size: 0,
    }
}

struct PendingOutBuffer {
    _bytes: Box<[u8]>,
    hdr: Box<WaveHdr>,
}

/// Native Windows PCM output sink over `winmm.dll` (`waveOut*`).
pub struct WinmmAudioSink {
    handle: *mut c_void,
    pending: Vec<PendingOutBuffer>,
}

// SAFETY: WinMM audio device handles (`HWAVEOUT`) are opaque OS handles safe to transfer
// between threads when access is exclusively synchronized (`&mut self`).
unsafe impl Send for WinmmAudioSink {}

impl Default for WinmmAudioSink {
    fn default() -> Self {
        Self {
            handle: null_mut(),
            pending: Vec::new(),
        }
    }
}

impl WinmmAudioSink {
    fn reclaim_completed(&mut self) {
        if self.handle.is_null() {
            return;
        }
        let handle = self.handle;
        self.pending.retain_mut(|buf| {
            if (buf.hdr.dw_flags & WHDR_DONE) != 0 {
                // SAFETY: `handle` is an open `HWAVEOUT` and `buf.hdr` was prepared on it.
                unsafe {
                    waveOutUnprepareHeader(handle, &mut *buf.hdr, size_of::<WaveHdr>() as u32);
                }
                false
            } else {
                true
            }
        });
    }
}

impl AudioSink for WinmmAudioSink {
    fn open(&mut self, format: AudioFormat) -> Result<(), String> {
        self.stop();
        let wfx = pcm_format(format);
        let mut handle: *mut c_void = null_mut();
        // SAFETY: `handle` and `wfx` are valid stack pointers for the duration of `waveOutOpen`.
        let rc = unsafe { waveOutOpen(&mut handle, WAVE_MAPPER, &wfx, 0, 0, 0) };
        if rc != 0 {
            return Err(format!("waveOutOpen failed with code {rc}"));
        }
        self.handle = handle;
        Ok(())
    }

    fn write_pcm_i16(&mut self, interleaved: &[i16]) -> Result<(), String> {
        if self.handle.is_null() || interleaved.is_empty() {
            return Ok(());
        }
        self.reclaim_completed();
        let mut bytes = Vec::with_capacity(interleaved.len() * 2);
        for s in interleaved {
            bytes.extend_from_slice(&s.to_le_bytes());
        }
        let mut boxed = bytes.into_boxed_slice();
        let mut hdr = Box::new(WaveHdr {
            lp_data: boxed.as_mut_ptr(),
            dw_buffer_length: boxed.len() as u32,
            dw_bytes_recorded: 0,
            dw_user: 0,
            dw_flags: 0,
            dw_loops: 0,
            lp_next: null_mut(),
            reserved: 0,
        });
        // SAFETY: `boxed` and `hdr` stay heap-pinned inside `self.pending` until unprepared.
        let rc = unsafe {
            let p = waveOutPrepareHeader(self.handle, &mut *hdr, size_of::<WaveHdr>() as u32);
            if p != 0 {
                p
            } else {
                waveOutWrite(self.handle, &mut *hdr, size_of::<WaveHdr>() as u32)
            }
        };
        if rc != 0 {
            return Err(format!("waveOutWrite failed with code {rc}"));
        }
        self.pending.push(PendingOutBuffer { _bytes: boxed, hdr });
        Ok(())
    }

    fn played_frames(&self) -> u64 {
        if self.handle.is_null() {
            return 0;
        }
        let mut mm = MmTime {
            w_type: TIME_SAMPLES,
            u_sample: 0,
            _pad: [0; 2],
        };
        // SAFETY: `self.handle` is open and `mm` has valid `MmTime` layout.
        let rc = unsafe { waveOutGetPosition(self.handle, &mut mm, size_of::<MmTime>() as u32) };
        if rc == 0 { u64::from(mm.u_sample) } else { 0 }
    }

    fn stop(&mut self) {
        if self.handle.is_null() {
            return;
        }
        // SAFETY: Resetting stops playback so all prepared headers can be safely unprepared and freed.
        unsafe {
            waveOutReset(self.handle);
            for buf in &mut self.pending {
                waveOutUnprepareHeader(self.handle, &mut *buf.hdr, size_of::<WaveHdr>() as u32);
            }
            waveOutClose(self.handle);
        }
        self.pending.clear();
        self.handle = null_mut();
    }
}

impl Drop for WinmmAudioSink {
    fn drop(&mut self) {
        self.stop();
    }
}

/// Native Windows microphone capture over `winmm.dll` (`waveIn*`).
pub struct WinmmMicSource {
    handle: *mut c_void,
    buffer: Box<[u8]>,
    hdr: Box<WaveHdr>,
    prepared: bool,
}

// SAFETY: WinMM `HWAVEIN` is an opaque OS handle synchronized via `&mut self`.
unsafe impl Send for WinmmMicSource {}

impl Default for WinmmMicSource {
    fn default() -> Self {
        let mut buffer = vec![0u8; 4096].into_boxed_slice();
        let hdr = Box::new(WaveHdr {
            lp_data: buffer.as_mut_ptr(),
            dw_buffer_length: buffer.len() as u32,
            dw_bytes_recorded: 0,
            dw_user: 0,
            dw_flags: 0,
            dw_loops: 0,
            lp_next: null_mut(),
            reserved: 0,
        });
        Self {
            handle: null_mut(),
            buffer,
            hdr,
            prepared: false,
        }
    }
}

impl MicSource for WinmmMicSource {
    fn open(&mut self, format: AudioFormat) -> Result<(), String> {
        self.close();
        let wfx = pcm_format(format);
        let mut handle: *mut c_void = null_mut();
        // SAFETY: `handle` and `wfx` are valid stack pointers for `waveInOpen`.
        let rc = unsafe { waveInOpen(&mut handle, WAVE_MAPPER, &wfx, 0, 0, 0) };
        if rc != 0 {
            return Err(format!("waveInOpen failed with code {rc}"));
        }
        self.handle = handle;
        self.hdr.lp_data = self.buffer.as_mut_ptr();
        self.hdr.dw_buffer_length = self.buffer.len() as u32;
        self.hdr.dw_flags = 0;
        // SAFETY: `self.buffer` and `self.hdr` outlive the capture session until `close()`.
        let prep = unsafe {
            let p = waveInPrepareHeader(self.handle, &mut *self.hdr, size_of::<WaveHdr>() as u32);
            if p != 0 {
                p
            } else {
                let a = waveInAddBuffer(self.handle, &mut *self.hdr, size_of::<WaveHdr>() as u32);
                if a != 0 { a } else { waveInStart(self.handle) }
            }
        };
        if prep != 0 {
            self.close();
            return Err(format!("waveInStart failed with code {prep}"));
        }
        self.prepared = true;
        Ok(())
    }

    fn read_chunk(&mut self, out: &mut Vec<i16>) -> Result<usize, String> {
        if self.handle.is_null() || !self.prepared {
            return Ok(0);
        }
        if (self.hdr.dw_flags & WHDR_DONE) == 0 {
            return Ok(0);
        }
        let recorded = (self.hdr.dw_bytes_recorded as usize).min(self.buffer.len());
        let count = recorded / 2;
        for pair in self.buffer[..count * 2].as_chunks::<2>().0 {
            out.push(i16::from_le_bytes(*pair));
        }
        self.hdr.dw_bytes_recorded = 0;
        self.hdr.dw_flags &= !WHDR_DONE;
        // SAFETY: `self.handle` is open and `self.hdr` remains prepared.
        let rc =
            unsafe { waveInAddBuffer(self.handle, &mut *self.hdr, size_of::<WaveHdr>() as u32) };
        if rc != 0 {
            return Err(format!("waveInAddBuffer failed with code {rc}"));
        }
        Ok(count)
    }

    fn close(&mut self) {
        if self.handle.is_null() {
            return;
        }
        // SAFETY: Resetting stops capture before unpreparing and closing `HWAVEIN`.
        unsafe {
            waveInReset(self.handle);
            if self.prepared {
                waveInUnprepareHeader(self.handle, &mut *self.hdr, size_of::<WaveHdr>() as u32);
                self.prepared = false;
            }
            waveInClose(self.handle);
        }
        self.handle = null_mut();
    }
}

impl Drop for WinmmMicSource {
    fn drop(&mut self) {
        self.close();
    }
}
