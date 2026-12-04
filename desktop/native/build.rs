use std::{env, fs, path::PathBuf, process::Command};

fn main() {
    let root = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../..");
    let out_dir = PathBuf::from(env::var_os("OUT_DIR").expect("Cargo output directory"));
    for lang in ["en", "pt-BR"] {
        let catalogue = format!("web/resources/lang/{lang}.json");
        println!("cargo:rerun-if-changed=../../{catalogue}");
        let output = Command::new("go")
            .current_dir(&root)
            .args(["run", "./desktop/nativebridge/cmd/nativecatalog", lang])
            .output()
            .expect("run the Go translation compiler");
        assert!(
            output.status.success(),
            "translation compiler: {}",
            String::from_utf8_lossy(&output.stderr)
        );
        fs::write(out_dir.join(format!("{lang}.catalogue")), output.stdout)
            .expect("write translations");
    }
    println!("cargo:rerun-if-changed=../../desktop/nativebridge/cmd/nativecatalog");
    println!("cargo:rerun-if-changed=ui");
    let debug = env::var("PROFILE").as_deref() != Ok("release");
    let config = slint_build::CompilerConfiguration::new()
        .with_edition((1, 19))
        .with_debug_info(debug)
        .embed_resources(slint_build::EmbedResourcesKind::EmbedFiles)
        .with_style("fluent".into());
    slint_build::compile_with_config("ui/app.slint", config).expect("compile Stuarty desktop UI");

    let target_os = env::var("CARGO_CFG_TARGET_OS").expect("Cargo target OS");
    let extension = if target_os == "windows" { ".exe" } else { "" };
    let helper = out_dir.join(format!("stuarty-nativebridge{extension}"));
    println!(
        "cargo:rustc-env=STUARTY_DEV_NATIVE_HELPER={}",
        helper.display()
    );
    if debug {
        build_helper(&root, &helper, &target_os);
    }
}

fn build_helper(root: &std::path::Path, output: &std::path::Path, target_os: &str) {
    for directory in [
        "desktop/nativebridge",
        "core",
        "service",
        "engine",
        "internal",
        "web/app",
        "web/resources/skills",
    ] {
        println!("cargo:rerun-if-changed=../../{directory}");
    }
    println!("cargo:rerun-if-changed=../../go.mod");
    println!("cargo:rerun-if-changed=../../go.sum");
    let target_arch = env::var("CARGO_CFG_TARGET_ARCH").expect("Cargo target architecture");
    let go_arch = match target_arch.as_str() {
        "x86_64" => "amd64",
        "aarch64" => "arm64",
        other => panic!("unsupported desktop target architecture: {other}"),
    };
    let go_os = if target_os == "macos" {
        "darwin"
    } else {
        target_os
    };
    let result = Command::new("go")
        .current_dir(root)
        .env("CGO_ENABLED", "0")
        .env("GOOS", go_os)
        .env("GOARCH", go_arch)
        .args(["build", "-trimpath", "-o"])
        .arg(output)
        .arg("./desktop/nativebridge/cmd/stuarty-nativebridge")
        .status()
        .expect("run the Go workspace helper build");
    assert!(result.success(), "build the Go workspace helper");
}
