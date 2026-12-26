//! The two commands: `probe` loads the runtime, `faces` runs YuNet over the frames of standard input.

use std::io::{Read, Write};
use std::time::Instant;

use ort::ep::{self, ExecutionProvider};
use ort::session::Session;
use ort::session::builder::{GraphOptimizationLevel, SessionBuilder};
use ort::value::Tensor;

use crate::protocol::{Args, HelperError, PROTOCOL, Provider, json_string};
use crate::yunet::{self, Face, Head};

const NMS_IOU: f32 = 0.3;
const MAX_FACES: usize = 16;

fn ort_err(code: &'static str, what: &str, e: &impl std::fmt::Display) -> HelperError {
	// Only the text of the runtime, never a path of this machine.
	HelperError::new(code, format!("{what}: {e}"))
}

fn load_environment(runtime: &str) -> Result<ort::environment::Environment, HelperError> {
	ort::init_from(runtime)
		.map_err(|e| {
			HelperError::new(
				"runtime_load",
				format!("the ONNX Runtime library could not be loaded: {e}"),
			)
		})?
		.with_name("stuarty-aihelper")
		.build()
		.map_err(|e| {
			ort_err(
				"runtime_load",
				"the ONNX Runtime environment could not be made",
				&e,
			)
		})
}

pub fn probe(args: &Args, out: &mut impl Write) -> Result<(), HelperError> {
	let _env = load_environment(&args.runtime)?;
	let directml = ep::DirectML::is_available().unwrap_or(false);
	writeln!(
		out,
		r#"{{"type":"probe","protocol":{PROTOCOL},"build":{},"directml":{directml}}}"#,
		json_string(ort::info())
	)
	.map_err(io_err)
}

fn io_err(e: std::io::Error) -> HelperError {
	HelperError::new("io", e.to_string())
}

struct Opened {
	session: Session,
	provider: &'static str,
}

fn builder(env: &ort::environment::Environment, args: &Args) -> Result<SessionBuilder, String> {
	let mut b = Session::builder(env)
		.map_err(|e| e.to_string())?
		.with_optimization_level(GraphOptimizationLevel::Level3)
		.map_err(|e| e.to_string())?;
	if args.threads > 0 {
		b = b
			.with_intra_threads(args.threads)
			.map_err(|e| e.to_string())?;
	}
	Ok(b)
}

/// The DirectML recommendations of the runtime: a fixed memory pattern off and no parallel execution.
fn open_directml(env: &ort::environment::Environment, args: &Args) -> Result<Session, String> {
	let mut b = builder(env, args)?
		.with_execution_providers([ep::DirectML::default().build().error_on_failure()])
		.map_err(|e| e.to_string())?
		.with_memory_pattern(false)
		.map_err(|e| e.to_string())?
		.with_parallel_execution(false)
		.map_err(|e| e.to_string())?;
	b.commit_from_file(&args.model).map_err(|e| e.to_string())
}

fn open(env: &ort::environment::Environment, args: &Args) -> Result<Opened, HelperError> {
	if args.provider != Provider::Cpu {
		match open_directml(env, args) {
			Ok(session) => {
				return Ok(Opened {
					session,
					provider: "directml",
				});
			}
			Err(e) if args.provider == Provider::DirectMl => {
				return Err(ort_err(
					"provider_unavailable",
					"DirectML could not be used",
					&e,
				));
			}
			Err(_) => {}
		}
	}

	let mut b = builder(env, args)
		.map_err(|e| ort_err("session", "the session could not be started", &e))?;
	let session = b
		.commit_from_file(&args.model)
		.map_err(|e| ort_err("model_load", "the model could not be loaded", &e))?;
	Ok(Opened {
		session,
		provider: "cpu",
	})
}

/// Reads one frame; `Ok(false)` is a clean end of input between frames.
fn read_frame(input: &mut impl Read, buf: &mut [u8]) -> Result<bool, HelperError> {
	let mut filled = 0;
	while filled < buf.len() {
		let n = input.read(&mut buf[filled..]).map_err(io_err)?;
		if n == 0 {
			return if filled == 0 {
				Ok(false)
			} else {
				Err(HelperError::new(
					"short_frame",
					"the input ended inside a frame",
				))
			};
		}
		filled += n;
	}
	Ok(true)
}

fn write_faces(out: &mut impl Write, index: u64, faces: &[Face]) -> Result<(), HelperError> {
	let mut line = format!(r#"{{"type":"frame","index":{index},"faces":["#);
	for (i, f) in faces.iter().enumerate() {
		if i > 0 {
			line.push(',');
		}
		line.push_str(&format!(
			r#"{{"x":{:.1},"y":{:.1},"w":{:.1},"h":{:.1},"score":{:.3}}}"#,
			f.x, f.y, f.w, f.h, f.score
		));
	}
	line.push_str("]}");
	writeln!(out, "{line}").map_err(io_err)
}

pub fn faces(args: &Args, input: &mut impl Read, out: &mut impl Write) -> Result<(), HelperError> {
	let env = load_environment(&args.runtime)?;
	let Opened {
		mut session,
		provider,
	} = open(&env, args)?;
	let input_name = session
		.inputs()
		.first()
		.map(|o| o.name().to_string())
		.ok_or_else(|| HelperError::new("model", "the model has no input"))?;
	writeln!(
		out,
		r#"{{"type":"ready","protocol":{PROTOCOL},"provider":"{provider}","width":{},"height":{}}}"#,
		args.width, args.height
	)
	.map_err(io_err)?;
	out.flush().map_err(io_err)?;

	let (w, h) = (args.width, args.height);
	let min_score = args.min_score_milli as f32 / 1000.0;
	let mut frame = vec![0_u8; w * h * 3];
	let (mut count, mut infer_us) = (0_u64, 0_u128);
	while read_frame(input, &mut frame)? {
		let started = Instant::now();
		let tensor = Tensor::from_array(([1_usize, 3, h, w], yunet::to_nchw_bgr(&frame, w, h)))
			.map_err(|e| ort_err("inference", "the frame could not be given to the model", &e))?;
		let outputs = session
			.run(ort::inputs![input_name.as_str() => tensor])
			.map_err(|e| ort_err("inference", "the model failed on a frame", &e))?;
		let get = |name: &str| -> Result<&[f32], HelperError> {
			let value = outputs.get(name).ok_or_else(|| {
				HelperError::new("model", format!("the model has no output {name}"))
			})?;
			value
				.try_extract_tensor::<f32>()
				.map(|(_, data)| data)
				.map_err(|e| ort_err("model", "an output is not a float tensor", &e))
		};
		let mut heads = Vec::with_capacity(3);
		for stride in yunet::STRIDES {
			heads.push(Head {
				stride,
				cls: get(&format!("cls_{stride}"))?,
				obj: get(&format!("obj_{stride}"))?,
				bbox: get(&format!("bbox_{stride}"))?,
			});
		}
		let found = yunet::decode(&heads, w, h, min_score, NMS_IOU, MAX_FACES);
		infer_us += started.elapsed().as_micros();
		write_faces(out, count, &found)?;
		count += 1;
	}
	writeln!(
		out,
		r#"{{"type":"done","frames":{count},"infer_ms":{}}}"#,
		infer_us / 1000
	)
	.map_err(io_err)
}

#[cfg(test)]
mod tests {
	use std::io::{self, Cursor, Read, Write};

	use super::*;

	struct ChunkedReader<'a> {
		data: &'a [u8],
		max_chunk: usize,
	}

	impl Read for ChunkedReader<'_> {
		fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
			if self.data.is_empty() || buf.is_empty() {
				return Ok(0);
			}
			let n = self.data.len().min(buf.len()).min(self.max_chunk);
			buf[..n].copy_from_slice(&self.data[..n]);
			self.data = &self.data[n..];
			Ok(n)
		}
	}

	struct FailingIo;

	impl Read for FailingIo {
		fn read(&mut self, _buf: &mut [u8]) -> io::Result<usize> {
			Err(io::Error::new(io::ErrorKind::BrokenPipe, "pipe closed"))
		}
	}

	impl Write for FailingIo {
		fn write(&mut self, _buf: &[u8]) -> io::Result<usize> {
			Err(io::Error::new(io::ErrorKind::BrokenPipe, "pipe closed"))
		}

		fn flush(&mut self) -> io::Result<()> {
			Ok(())
		}
	}

	#[test]
	fn read_frame_returns_false_on_clean_eof() {
		let mut input = Cursor::new(Vec::<u8>::new());
		let mut frame = [0_u8; 12];
		let got = read_frame(&mut input, &mut frame).expect("clean EOF must not error");
		assert!(!got, "empty stream must signal clean EOF");
	}

	#[test]
	fn read_frame_reassembles_split_chunks_then_reaches_eof() {
		let payload: Vec<u8> = (1_u8..=12_u8).collect();
		let mut input = ChunkedReader {
			data: &payload,
			max_chunk: 3,
		};
		let mut frame = [0_u8; 12];

		assert!(
			read_frame(&mut input, &mut frame).expect("first frame should succeed"),
			"expected first frame to be read"
		);
		assert_eq!(frame, payload.as_slice(), "split-chunk bytes must match");

		assert!(
			!read_frame(&mut input, &mut frame).expect("EOF after full frame must succeed"),
			"expected clean EOF after last frame"
		);
	}

	#[test]
	fn read_frame_rejects_truncated_frame_as_short_frame() {
		let partial = [9_u8; 5];
		let mut input = ChunkedReader {
			data: &partial,
			max_chunk: 2,
		};
		let mut frame = [0_u8; 12];

		let err = read_frame(&mut input, &mut frame).expect_err("truncated frame must error");
		assert_eq!(err.code, "short_frame", "unexpected error code: {err:?}");
	}

	#[test]
	fn read_frame_propagates_io_errors() {
		let mut input = FailingIo;
		let mut frame = [0_u8; 12];

		let err = read_frame(&mut input, &mut frame).expect_err("broken pipe must error");
		assert_eq!(err.code, "io", "unexpected error code: {err:?}");
	}

	#[test]
	fn write_faces_emits_empty_frame_json_line() {
		let mut out = Vec::new();
		write_faces(&mut out, 0, &[]).expect("writing empty faces must succeed");

		let text = String::from_utf8(out).expect("output must be valid UTF-8");
		assert_eq!(text, "{\"type\":\"frame\",\"index\":0,\"faces\":[]}\n");
	}

	#[test]
	fn write_faces_formats_multiple_faces_as_json_line() {
		let faces = [
			Face {
				x: 10.25,
				y: 20.5,
				w: 30.0,
				h: 40.75,
				score: 0.9125,
			},
			Face {
				x: 100.0,
				y: 50.0,
				w: 64.0,
				h: 64.0,
				score: 0.75,
			},
		];
		let mut out = Vec::new();
		write_faces(&mut out, 7, &faces).expect("writing faces must succeed");

		let text = String::from_utf8(out).expect("output must be valid UTF-8");
		assert_eq!(
			text,
			"{\"type\":\"frame\",\"index\":7,\"faces\":[{\"x\":10.2,\"y\":20.5,\"w\":30.0,\"h\":40.8,\"score\":0.913},{\"x\":100.0,\"y\":50.0,\"w\":64.0,\"h\":64.0,\"score\":0.750}]}\n"
		);
	}

	#[test]
	fn write_faces_propagates_io_errors() {
		let mut out = FailingIo;
		let err = write_faces(&mut out, 1, &[]).expect_err("broken pipe must error");
		assert_eq!(err.code, "io", "unexpected error code: {err:?}");
	}
}
