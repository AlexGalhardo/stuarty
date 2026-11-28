package wire

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// Media fetches a file a provider named in an answer (SDD-016 section 6.1 and the section of the native media
// providers). The URL is untrusted text: it must be https (http only on a loopback host, which the gate allows
// for the tests alone), name a host the connection lists, and carry no credential of any kind. The request
// sends no header of the adapter, so the key never goes to a media host, and the client of a connection follows
// no redirect, so it cannot be sent anywhere else either. The body is read to limit bytes, and the content
// type must be one of kinds (a prefix such as "image/"): an HTML page or a JSON error is never taken as a file.
func Media(
	ctx context.Context, c connections.Credential, rawURL string, limit int64, kinds ...string,
) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || u.User != nil {
		return nil, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	if !slices.Contains(c.Connection.Hosts, strings.ToLower(u.Hostname())) {
		// The gate would refuse it too; saying so here keeps a request from being built for a host the person
		// never listed.
		return nil, outbound.ErrDestination
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), http.NoBody)
	if err != nil {
		return nil, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	res, err := c.Client.Do(req)
	if err != nil {
		return nil, transportError(ctx, err)
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, StatusError(res.StatusCode, res.Header.Get("Retry-After"), nil)
	}

	if !typeAllowed(res.Header.Get("Content-Type"), kinds) {
		return nil, &providers.Error{Kind: providers.KindUnreadable, Status: res.StatusCode}
	}

	return readBounded(res, limit)
}

func typeAllowed(contentType string, kinds []string) bool {
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))

	// Storage hosts often label a file application/octet-stream or binary/octet-stream; the signature check
	// of the caller (core/provider.CheckImage, CheckVideo) decides what the bytes are.
	if ct == "application/octet-stream" || ct == "binary/octet-stream" {
		return true
	}

	return slices.ContainsFunc(kinds, func(k string) bool { return strings.HasPrefix(ct, k) })
}

// Every polls a task: it calls step at each interval until it says it is done or fails, or the context ends.
// The first call is made at once.
func Every(ctx context.Context, interval time.Duration, step func(ctx context.Context) (done bool, err error)) error {
	t := time.NewTimer(0)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}

		done, err := step(ctx)
		if err != nil || done {
			return err
		}

		t.Reset(interval)
	}
}

// ModelPath turns a model id that names a path at the provider (Higgsfield, fal.ai) into the path of a request,
// and says false for an id that is not safe to put in one: an empty segment, a dot segment, or a character that
// provider.ValidModel does not allow. The model id is text a person or an agent typed, so it never reaches a
// URL unchecked.
func ModelPath(model string) (string, bool) {
	if model == "" || strings.HasPrefix(model, "/") || strings.HasSuffix(model, "/") {
		return "", false
	}

	for seg := range strings.SplitSeq(model, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.IndexFunc(seg, notSegmentRune) >= 0 {
			return "", false
		}
	}

	return "/" + model, true
}

// Ratio reduces a size "<width>x<height>" to the aspect ratio "w:h" of its sides, and says false for a size that
// is not two whole numbers.
func Ratio(size string) (string, bool) {
	ws, hs, ok := strings.Cut(size, "x")
	if !ok {
		return "", false
	}

	w, werr := strconv.Atoi(ws)
	h, herr := strconv.Atoi(hs)

	if werr != nil || herr != nil || w <= 0 || h <= 0 {
		return "", false
	}

	g := gcd(w, h)

	return strconv.Itoa(w/g) + ":" + strconv.Itoa(h/g), true
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}

	return a
}

// notSegmentRune is true for a character a path segment of a model id may not hold: only letters, digits, dot,
// underscore and dash are taken, so no percent sign, colon, query or space can change the address.
func notSegmentRune(r rune) bool {
	return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-')
}
