package migrations

import "github.com/AlexGalhardo/vukem/schema"

const artifactKindsWithVideoAnalysis = `'probe','normalized','proxy','thumbnails','peaks','silence','loudness','speech','beats','frames','chunks','transcript','facetrack','videoanalysis'`

// The result of a video_analysis job is an artifact: the motion of the camera, the path of a box or the levels of
// the picture of a range of a video (SDD-004 section 3.19, SDD-005 section 5).
func m20261128120000ArtifactsVideoanalysisKind() schema.Migration {
	return schema.Migration{
		ID: "20261128120000_artifacts_videoanalysis_kind",
		Up: func(s *schema.Schema) error { return rebuildArtifacts(s, artifactKindsWithVideoAnalysis) },
		Down: func(s *schema.Schema) error {
			// An analysis cannot be kept under the narrower check; it is derived data and a job writes it again.
			if err := s.Raw(`DELETE FROM artifacts WHERE kind = 'videoanalysis'`); err != nil {
				return err
			}

			return rebuildArtifacts(s, artifactKindsWithFacetrack)
		},
	}
}
