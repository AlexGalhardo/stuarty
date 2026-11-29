package service

import (
	"context"
	"os"
	"path/filepath"
	"strconv"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/project"
	"github.com/AlexGalhardo/stuarty/core/recording"
	"github.com/AlexGalhardo/stuarty/service/recordings"
)

// Where the take of a RecordingConfirm goes (SDD-025 section 21.6).

// confirmTarget is the project the take goes to, and whether it was already added to the one it is in.
func (s *svc) confirmTarget(
	ctx context.Context, c Caller, r recordings.Row, projectID string,
) (target string, added bool, err error) {
	state, review := recording.State(r.State), recording.Review(r.Review)
	added = recording.Placeable(state, review)

	if projectID != "" && projectID != r.ProjectID {
		return projectID, added, s.checkAttach(ctx, c, r, projectID)
	}

	if _, cerr := recording.Confirm(state, review); cerr != nil {
		return "", false, notConfirmable(r)
	}

	return r.ProjectID, false, nil
}

func notConfirmable(r recordings.Row) *Error {
	return newError(command.CodeInvalidState, "the recording is %s and cannot be added.", r.State)
}

// checkAttach checks that the recording may go to another project of the caller.
func (s *svc) checkAttach(ctx context.Context, c Caller, r recordings.Row, projectID string) error {
	if _, err := s.authorizeProject(ctx, "RecordingConfirm", projectID); err != nil {
		return err
	}

	if err := s.recordingProject(ctx, c, projectID, false); err != nil {
		return err
	}

	from, err := s.store.Productions().Get(ctx, r.ProjectID)
	if err != nil {
		return projectNotFound(r.ProjectID, err)
	}

	to, err := s.store.Productions().Get(ctx, projectID)
	if err != nil {
		return projectNotFound(projectID, err)
	}

	if recording.Attach(recording.State(r.State), from.Standalone, to.Standalone) != nil {
		return newError(command.CodeInvalidState, "the recording cannot go to the project %s.", projectID).
			withPath("project_id").
			withHint("only a ready take of a standalone session goes to a project, and to one that is not a session")
	}

	return nil
}

// takeFiles is what the import of the tracks reads. The bytes of a take that was added are in the store, so the
// other project uses the same files.
func takeFiles(folder string, tracks []recording.Track, added bool) ([]ImportFile, *Error) {
	files := make([]ImportFile, 0, len(tracks))

	for _, t := range tracks {
		if added {
			files = append(files, ImportFile{Hash: t.AssetHash})

			continue
		}

		p := filepath.Join(folder, t.File)
		if _, err := os.Stat(p); err != nil {
			return nil, newError(CodeCaptureFailed, "the file of the recording is gone.").withDetail("reason", "io")
		}

		files = append(files, ImportFile{Path: p, recording: true, soundKind: t.Kind.SoundKind()})
	}

	return files, nil
}

// recordingTimeline is the timeline a recording is added to: the first one of the project. A project can hold
// only a text (D-134): the take brings its first timeline, as adding a video to it does.
func (s *svc) recordingTimeline(ctx context.Context, projectID string, fps int) (string, error) {
	tls, err := s.store.Productions().ActiveTimelines(ctx, projectID)
	if err != nil {
		return "", asError(err)
	}

	if len(tls) > 0 {
		return tls[0].TimelineID, nil
	}

	res, err := s.ProjectItemAdd(ctx, ProjectItemAddRequest{
		ProjectID: projectID, Kind: string(project.Timeline), Title: recordingTitle,
		Preset: recordingPreset, FPS: strconv.Itoa(recording.FPSOrDefault(fps)),
	})
	if err != nil {
		return "", err
	}

	return res.Item.TimelineID, nil
}

// trashEmptySession puts the standalone session of a take that left it, or was discarded, in the trash, where a
// person can restore it. A session that holds anything else stays. It is a tidy-up: a refusal changes nothing.
func (s *svc) trashEmptySession(ctx context.Context, id string) {
	head, err := s.store.Productions().Get(ctx, id)
	if err != nil || !head.Standalone || head.State == ProjectTrashed || head.Timelines > 1 ||
		head.Timeline.Summary.Items > 0 || head.Timeline.Summary.Assets > 0 {
		return
	}

	_, _ = s.ProjectTrash(ctx, ProjectTrashRequest{ProjectID: id})
}
