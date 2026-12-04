//! Image Editor export helpers (PNG / JPEG / WebP) and `stuarty-renderer` parity check.

use crate::json::Value;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ImageExportFormat {
    Png,
    Jpeg,
    WebP,
}

impl ImageExportFormat {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::Png => "png",
            Self::Jpeg => "jpeg",
            Self::WebP => "webp",
        }
    }

    pub fn parse(raw: &str) -> Self {
        match raw.trim().to_ascii_lowercase().as_str() {
            "jpg" | "jpeg" => Self::Jpeg,
            "webp" => Self::WebP,
            _ => Self::Png,
        }
    }
}

pub fn build_export_request(image_id: &str, format: ImageExportFormat, quality: i32) -> Value {
    let mut fields = vec![
        ("image_id", Value::from(image_id)),
        ("format", Value::from(format.as_str())),
    ];
    if format != ImageExportFormat::Png {
        fields.push(("quality", Value::from(quality.clamp(1, 100))));
    }
    Value::object(fields)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::media::frame::NativeRenderer;
    use stuarty_renderer::host::{Limits, Renderer};

    #[test]
    fn export_builds_png_jpeg_webp_requests_and_matches_renderer_output() {
        let png = build_export_request("img_1", ImageExportFormat::Png, 90);
        assert_eq!(png.str_field("format"), "png");
        assert!(png.get("quality").is_none());

        let jpg = build_export_request("img_1", ImageExportFormat::parse("jpeg"), 88);
        assert_eq!(jpg.str_field("format"), "jpeg");
        assert_eq!(jpg.i64_field("quality"), 88);

        let webp = build_export_request("img_1", ImageExportFormat::parse("webp"), 85);
        assert_eq!(webp.str_field("format"), "webp");

        // Prove native preview buffer matches direct `stuarty_renderer::host::Renderer`.
        let plan = br##"{"version":1,"output":{"width":32,"height":32,"scale":1},"plan":{"frame":0,"width":32,"height":32,"background":"#4339cc","transparent":false,"layers":[]}}"##;
        let native = NativeRenderer::default().render_rgba(plan, 32, 32).unwrap();
        let mut expected = vec![0u8; 32 * 32 * 4];
        Renderer::new(Limits::default())
            .render(plan, &mut expected)
            .unwrap();
        assert_eq!(native, expected);
    }
}
