// Every build is a window program on Windows: a debug build would otherwise bring a console window with it.
#![windows_subsystem = "windows"]

use std::process::ExitCode;

use stuarty_desktop::Options;
use stuarty_desktop::route::Route;

const USAGE: &str = "usage: stuarty-desktop [--route <screen>[:<id>]] [--light]";

fn main() -> ExitCode {
	let mut options = Options::default();
	let mut args = std::env::args().skip(1);

	while let Some(arg) = args.next() {
		match arg.as_str() {
			"--light" => options.light = true,
			"--route" => match args.next().as_deref().and_then(Route::parse) {
				Some(route) => options.route = Some(route),
				None => return usage(),
			},
			_ => return usage(),
		}
	}

	stuarty_desktop::run(options);

	ExitCode::SUCCESS
}

fn usage() -> ExitCode {
	eprintln!("{USAGE}");

	ExitCode::from(2)
}
