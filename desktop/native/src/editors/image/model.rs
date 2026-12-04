//! Image Editor AI retouching dialog (SDD-016 §6.5, epic 114, epic 131).
//! Every AI image operation displays plain-text privacy/cost notices and routes through
//! `service.ImageModelEdit` (entering the approval queue).

use crate::json::Value;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum RetouchOperation {
    RemoveBackground,
    GenerativeFill,
    MagicEraser,
    MagicExpand,
    Upscale,
}

impl RetouchOperation {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::RemoveBackground => "remove_background",
            Self::GenerativeFill => "generative_fill",
            Self::MagicEraser => "magic_eraser",
            Self::MagicExpand => "magic_expand",
            Self::Upscale => "upscale",
        }
    }

    pub fn parse(raw: &str) -> Option<Self> {
        match raw {
            "remove_background" => Some(Self::RemoveBackground),
            "generative_fill" => Some(Self::GenerativeFill),
            "magic_eraser" => Some(Self::MagicEraser),
            "magic_expand" => Some(Self::MagicExpand),
            "upscale" => Some(Self::Upscale),
            _ => None,
        }
    }
}

/// Plain-text privacy and approval notice shown before any paid/outbound model call.
pub fn privacy_and_cost_notice(portuguese: bool, provider: &str, estimated_cost: &str) -> String {
    if portuguese {
        format!(
            "Esta operação envia os pixels desta camada para o provedor conectado ({provider}). Custo estimado: {estimated_cost}. A solicitação entra na fila de aprovação antes de qualquer envio."
        )
    } else {
        format!(
            "This operation sends this layer's pixels to your connected provider ({provider}). Estimated cost: {estimated_cost}. The request enters the approval queue before anything leaves your machine."
        )
    }
}

/// Builds the `image.model_edit` payload for `service.Service.ImageModelEdit`.
pub fn build_model_edit_request(
    image_id: &str,
    layer_id: &str,
    op: RetouchOperation,
    connection_id: &str,
    model: &str,
    prompt: &str,
) -> Value {
    let mut fields = vec![
        ("image_id", Value::from(image_id)),
        ("layer_id", Value::from(layer_id)),
        ("operation", Value::from(op.as_str())),
        ("connection_id", Value::from(connection_id)),
        ("model", Value::from(model)),
    ];
    if !prompt.trim().is_empty() {
        fields.push(("prompt", Value::from(prompt.trim())));
    }
    Value::object(fields)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn model_retouching_builds_approval_request_and_plain_text_notices() {
        let notice_en = privacy_and_cost_notice(false, "OpenAI", "$0.04");
        assert!(notice_en.contains("approval queue"));
        assert!(!notice_en.contains('<'));

        let notice_pt = privacy_and_cost_notice(true, "OpenAI", "$0.04");
        assert!(notice_pt.contains("fila de aprovação"));

        let req = build_model_edit_request(
            "img_1",
            "lyr_1",
            RetouchOperation::GenerativeFill,
            "conn_1",
            "gpt-image-1",
            "warm studio lighting",
        );
        assert_eq!(req.str_field("image_id"), "img_1");
        assert_eq!(req.str_field("operation"), "generative_fill");
        assert_eq!(req.str_field("prompt"), "warm studio lighting");
    }
}
