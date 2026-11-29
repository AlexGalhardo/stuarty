package figma

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/untrusted"
)

// Frame is a frame, section or component at the top level of a page. The name is text of the file, so
// it is untrusted (SDD-007 section 8).
type Frame struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"   untrusted:"true"`
	Type   string  `json:"type"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Page is a page (a node of type CANVAS) with its frames.
type Page struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"   untrusted:"true"`
	Frames []Frame `json:"frames"`
}

// FileFrames is what ListFrames reads of a file.
type FileFrames struct {
	Name  string `json:"name"  untrusted:"true"`
	Pages []Page `json:"pages"`
	// Truncated says that the file has more pages or frames than the 5000 that are kept.
	Truncated bool `json:"truncated"`
}

type node struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Children []node `json:"children"`
	Box      *struct {
		Width  float64 `json:"width"`
		Height float64 `json:"height"`
	} `json:"absoluteBoundingBox"`
}

var frameTypes = map[string]bool{"FRAME": true, "SECTION": true, "COMPONENT": true, "COMPONENT_SET": true}

// ListFrames reads the pages and top-level frames of a file (GET /v1/files/{key}?depth=2).
func (c *Client) ListFrames(ctx context.Context, cred connections.Credential, fileKey string) (FileFrames, error) {
	if !coreconn.ValidFigmaKey(fileKey) {
		return FileFrames{}, fail(KindInvalid, "file_key", 0)
	}

	a, err := c.credential(ctx, cred)
	if err != nil {
		return FileFrames{}, err
	}

	u := c.api("/v1/files/"+url.PathEscape(fileKey), url.Values{"depth": {"2"}})

	res, err := c.do(ctx, cred.Client, a, http.MethodGet, u, http.NoBody, nil)
	if err != nil {
		return FileFrames{}, err
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return FileFrames{}, failed(res)
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, maxFileBody+1))
	if err != nil {
		return FileFrames{}, fail(KindUnavailable, "read", res.StatusCode)
	}

	if len(body) > maxFileBody {
		return FileFrames{}, fail(KindTooLarge, "file_body", res.StatusCode)
	}

	var doc struct {
		Name     string `json:"name"`
		Document node   `json:"document"`
	}

	if json.Unmarshal(body, &doc) != nil {
		return FileFrames{}, fail(KindUnavailable, "unreadable", res.StatusCode)
	}

	return collect(doc.Name, &doc.Document), nil
}

// cleanName is a name as the product holds it: cleaned of control, bidirectional and invisible characters
// and cut. It is still untrusted text.
func cleanName(name string) string {
	kept, _ := untrusted.Cut(untrusted.Clean(name), maxName)

	return kept
}

// collect keeps the pages and frames whose id is one (a name that poses as an id is free text), up to
// maxFrames in all.
func collect(name string, root *node) FileFrames {
	out := FileFrames{Name: cleanName(name)}
	total := 0

	full := func() bool {
		out.Truncated = out.Truncated || total == maxFrames
		total = min(total+1, maxFrames)

		return out.Truncated
	}

	for i := range root.Children {
		page := &root.Children[i]
		if page.Type != "CANVAS" || !coreconn.ValidFigmaNodeID(page.ID) {
			continue
		}

		if full() {
			return out
		}

		p := Page{ID: page.ID, Name: cleanName(page.Name)}

		for j := range page.Children {
			n := &page.Children[j]
			if !frameTypes[n.Type] || !coreconn.ValidFigmaNodeID(n.ID) {
				continue
			}

			if full() {
				break
			}

			f := Frame{ID: n.ID, Name: cleanName(n.Name), Type: n.Type}
			if n.Box != nil {
				f.Width, f.Height = n.Box.Width, n.Box.Height
			}

			p.Frames = append(p.Frames, f)
		}

		out.Pages = append(out.Pages, p)
	}

	return out
}

// Render asks Figma to render nodes (GET /v1/images/{key}) and returns the address of each image, by
// node id. A node Figma could not render has no entry. The addresses are text of the answer: they are
// data until Fetch has checked them against the hosts of the connection.
func (c *Client) Render(
	ctx context.Context, cred connections.Credential, fileKey string, ids []string, format string, scale float64,
) (map[string]string, error) {
	switch {
	case !coreconn.ValidFigmaKey(fileKey):
		return nil, fail(KindInvalid, "file_key", 0)
	case coreconn.ValidFigmaNodeIDs(ids) != nil:
		return nil, fail(KindInvalid, "node_ids", 0)
	case !coreconn.FigmaImageFormat(format):
		return nil, fail(KindInvalid, "format", 0)
	case !coreconn.ValidFigmaScale(scale):
		return nil, fail(KindInvalid, "scale", 0)
	}

	a, err := c.credential(ctx, cred)
	if err != nil {
		return nil, err
	}

	q := url.Values{
		"ids": {strings.Join(ids, ",")}, "format": {format}, "scale": {strconv.FormatFloat(scale, 'f', -1, 64)},
	}

	res, err := c.do(
		ctx,
		cred.Client,
		a,
		http.MethodGet,
		c.api("/v1/images/"+url.PathEscape(fileKey), q),
		http.NoBody,
		nil,
	)
	if err != nil {
		return nil, err
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return nil, failed(res)
	}

	body, _ := io.ReadAll(io.LimitReader(res.Body, maxJSONBody))

	var doc struct {
		Err    json.RawMessage    `json:"err"`
		Images map[string]*string `json:"images"`
	}

	if json.Unmarshal(body, &doc) != nil {
		return nil, fail(KindUnavailable, "unreadable", res.StatusCode)
	}

	if e := bytes.TrimSpace(doc.Err); len(e) > 0 && !bytes.Equal(e, []byte("null")) {
		return nil, fail(KindInvalid, "render_refused", res.StatusCode)
	}

	out := make(map[string]string, len(ids))

	for _, id := range ids {
		if u := doc.Images[id]; u != nil && *u != "" {
			out[id] = *u
		}
	}

	return out, nil
}

// Image is one rendered frame.
type Image struct {
	NodeID string
	Mime   string
	Data   []byte
}

// Fetch downloads one rendered image. The address must be https (or http on loopback, for a test), have
// no userinfo and name a host the connection lists, exactly: a host that arrived in an answer never
// widens the list (D-166). The request carries no credential, and a redirect is refused. The body is
// read through a limit of one byte more than MaxImageBytes, and its first bytes must be a PNG or a
// JPEG whatever the headers say.
func (c *Client) Fetch(ctx context.Context, cred connections.Credential, rawURL string) (Image, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" || u.User != nil || len(rawURL) > 4096 {
		return Image{}, fail(KindRefused, "image_url", 0)
	}

	if u.Scheme != "https" && (u.Scheme != "http" || !coreconn.Loopback(u.Hostname())) {
		return Image{}, fail(KindRefused, "image_scheme", 0)
	}

	if !listed(cred.Connection.Hosts, u.Hostname()) {
		e := fail(KindRefused, ReasonImageHostNotListed, 0)
		if h := strings.ToLower(u.Hostname()); coreconn.ValidFigmaImageHost(h) {
			e.Host = h
		}

		return Image{}, e
	}

	res, err := c.do(ctx, cred.Client, nil, http.MethodGet, u.String(), http.NoBody, nil)
	if err != nil {
		return Image{}, err
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return Image{}, failed(res)
	}

	if res.ContentLength > c.cfg.MaxImage {
		return Image{}, fail(KindTooLarge, "size", res.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(res.Body, c.cfg.MaxImage+1))
	if err != nil {
		return Image{}, fail(KindUnavailable, "read", res.StatusCode)
	}

	if int64(len(data)) > c.cfg.MaxImage {
		return Image{}, fail(KindTooLarge, "stream", res.StatusCode)
	}

	mime := sniff(data)
	if mime == "" {
		return Image{}, fail(KindInvalid, "not_an_image", res.StatusCode)
	}

	return Image{Mime: mime, Data: data}, nil
}

func listed(hosts []string, host string) bool {
	for _, h := range hosts {
		if strings.EqualFold(h, host) {
			return true
		}
	}

	return false
}

func sniff(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	default:
		return ""
	}
}

// ImportRequest asks for frames of one file as images.
type ImportRequest struct {
	FileKey string
	NodeIDs []string
	Format  string
	Scale   float64
}

// ImportResult holds the images and the nodes that Figma could not render.
type ImportResult struct {
	Images []Image
	Failed []string
}

// Import renders the nodes and downloads each image, in the order asked. Every image counts against
// MaxImportBytes; the library takes them through the normal ingest, with the source
// figma:<file key>:<node id>.
func (c *Client) Import(ctx context.Context, cred connections.Credential, req ImportRequest) (ImportResult, error) {
	urls, err := c.Render(ctx, cred, req.FileKey, req.NodeIDs, req.Format, req.Scale)
	if err != nil {
		return ImportResult{}, err
	}

	var out ImportResult

	var total int64

	for _, id := range req.NodeIDs {
		u, ok := urls[id]
		if !ok {
			out.Failed = append(out.Failed, id)

			continue
		}

		img, err := c.Fetch(ctx, cred, u)
		if err != nil {
			return ImportResult{}, err
		}

		if total += int64(len(img.Data)); total > c.cfg.MaxImport {
			return ImportResult{}, fail(KindTooLarge, "import", 0)
		}

		img.NodeID = id
		out.Images = append(out.Images, img)
	}

	return out, nil
}
