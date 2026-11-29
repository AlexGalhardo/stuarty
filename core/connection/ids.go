package connection

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits of the requests that reach Drive and Figma (SDD-014 sections 14.2 and 14.3).
const (
	DrivePageDefault = 50
	DrivePageMax     = 100
	MaxDriveQuery    = 200
	MaxFigmaNodes    = 50
	FigmaScaleMin    = 0.01
	FigmaScaleMax    = 4.0
)

// DriveFolderMime is the mime type of a folder of Drive (the page search-files, 2026-11-28).
const DriveFolderMime = "application/vnd.google-apps.folder"

var (
	driveID   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	figmaKey  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	figmaNode = regexp.MustCompile(`^[0-9A-Za-z:;_-]{1,64}$`)
)

// ValidDriveID says whether id is safe to put in a path or a query: Drive ids are letters, digits,
// dash and underscore.
func ValidDriveID(id string) bool { return driveID.MatchString(id) }

// ValidFigmaKey says whether key is safe to put in a path.
func ValidFigmaKey(key string) bool { return figmaKey.MatchString(key) }

// ValidFigmaNodeIDs checks the ids of the nodes to render: at most MaxFigmaNodes, each made of
// letters, digits, colon, semicolon, dash and underscore, so none can carry a comma, an ampersand or a
// space into the list of the query.
func ValidFigmaNodeIDs(ids []string) error {
	if len(ids) == 0 || len(ids) > MaxFigmaNodes {
		return fmt.Errorf("name 1 to %d nodes", MaxFigmaNodes)
	}

	seen := map[string]bool{}

	for _, id := range ids {
		if !figmaNode.MatchString(id) {
			return errors.New("a node id is letters, digits, : ; - and _, at most 64 characters")
		}

		if seen[id] {
			return errors.New("a node is named twice")
		}

		seen[id] = true
	}

	return nil
}

// FigmaImageFormat says whether format is one the library imports.
func FigmaImageFormat(format string) bool { return format == "png" || format == "jpg" }

// ValidFigmaScale says whether scale is in the range the page documents, 0.01 to 4.
func ValidFigmaScale(scale float64) bool {
	return !math.IsNaN(scale) && scale >= FigmaScaleMin && scale <= FigmaScaleMax
}

// DrivePageSize returns the page size to ask for: the default when n is 0, and an error outside 1 to 100.
func DrivePageSize(n int) (int, error) {
	switch {
	case n == 0:
		return DrivePageDefault, nil
	case n < 0 || n > DrivePageMax:
		return 0, fmt.Errorf("the page size is 1 to %d", DrivePageMax)
	default:
		return n, nil
	}
}

// DriveQuery builds the q of files.list: the files of one folder (when named) that are not in the
// trash and whose name contains the text (when given). A backslash and a single quote in a value are
// escaped with a backslash, as the page search-files shows; the text can then not leave its quotes.
func DriveQuery(folderID, text string) (string, error) {
	terms := []string{"trashed = false"}

	if folderID != "" {
		if !ValidDriveID(folderID) {
			return "", errors.New("the folder id is not valid")
		}

		terms = append([]string{"'" + folderID + "' in parents"}, terms...)
	}

	text = strings.TrimSpace(text)
	if text != "" {
		if utf8.RuneCountInString(text) > MaxDriveQuery || !utf8.ValidString(text) ||
			strings.ContainsFunc(text, unicode.IsControl) {
			return "", fmt.Errorf("the search text is at most %d characters with no control character", MaxDriveQuery)
		}

		text = strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(text)
		terms = append(terms, "name contains '"+text+"'")
	}

	return strings.Join(terms, " and "), nil
}

// DriveMedia says which kind of media a mime type is (image, video or audio), or false when the
// product does not import it. A Google Docs, Sheets or Slides file is not media: it cannot be
// downloaded with alt=media.
func DriveMedia(mime string) (string, bool) {
	mime = strings.ToLower(strings.TrimSpace(mime))

	switch {
	case strings.HasPrefix(mime, "video/"):
		return acceptVideo, true
	case strings.HasPrefix(mime, "image/"):
		return acceptImage, true
	case strings.HasPrefix(mime, "audio/"):
		return acceptAudio, true
	default:
		return "", false
	}
}
