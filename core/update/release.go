package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Where releases are. These are constants on purpose: nothing the user sets or the environment holds can send the
// updater to another host. A test reaches a fake host through Source.Client's transport, which changes where a
// request goes and not what it asks for.
const (
	repo         = "artysan-code/kedalio"
	latestURL    = "https://api.github.com/repos/" + repo + "/releases/latest"
	downloadBase = "https://github.com/" + repo + "/releases/download/"
	// ReleasesURL is where the notes of every release are.
	ReleasesURL = "https://github.com/" + repo + "/releases/"
	// userAgent says nothing about the owner, the installation or the version.
	userAgent = "kedalio-update"
)

// What a download may weigh and take. Release archives are about 15 MB; the margins are wide but finite.
const (
	maxAPIBody     = 1 << 20
	maxSums        = 64 << 10
	apiTimeout     = 15 * time.Second
	archiveTimeout = 5 * time.Minute
)

// maxArchive is a variable so that a test can lower it.
var maxArchive int64 = 200 << 20

// Source is the place releases are fetched from: the real one, with a zero value.
type Source struct {
	// Client is nil for the default: https only, redirects too, five at most.
	Client *http.Client
}

func (s Source) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != "https" {
			return errors.New("a redirect to a non-https address")
		}
		return nil
	}}
}

// get opens a GET of url (always https) and checks the status and the declared size.
func (s Source) get(ctx context.Context, url string, limit int64) (*http.Response, error) {
	if !strings.HasPrefix(url, "https://") {
		return nil, fmt.Errorf("refusing %s: not https", url)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s answered %s", url, resp.Status)
	}
	if resp.ContentLength > limit {
		resp.Body.Close()
		return nil, fmt.Errorf("%s is %d bytes, more than the %d allowed", url, resp.ContentLength, limit)
	}
	return resp, nil
}

// copyLimited copies at most limit bytes and fails on one more: a server that lies about the length is cut off here.
func copyLimited(dst io.Writer, src io.Reader, limit int64) error {
	n, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return fmt.Errorf("more than the %d bytes allowed", limit)
	}
	return nil
}

func (s Source) fetch(ctx context.Context, url string, limit int64, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := s.get(ctx, url, limit)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var b bytes.Buffer
	if err := copyLimited(&b, resp.Body, limit); err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	return b.Bytes(), nil
}

// Latest asks GitHub for the newest published release (a draft or a prerelease is never «latest») and returns its
// version. The answer is outside input: only a strict vX.Y.Z tag is accepted.
func (s Source) Latest(ctx context.Context) (Version, error) {
	b, err := s.fetch(ctx, latestURL, maxAPIBody, apiTimeout)
	if err != nil {
		return Version{}, err
	}
	var r struct {
		Tag string `json:"tag_name"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return Version{}, fmt.Errorf("the release answer is not JSON: %w", err)
	}
	v, ok := ParseTag(r.Tag)
	if !ok {
		return Version{}, errors.New("the latest release has a tag that is not vX.Y.Z")
	}
	return v, nil
}

// ReleaseNotes is the page of one release.
func ReleaseNotes(v Version) string { return ReleasesURL + "tag/v" + v.String() }

// sumFor finds the checksum of name in the text of a SHA256SUMS file (`<hex>  <name>` or `<hex> *<name>`).
func sumFor(sums []byte, name string) (string, error) {
	for _, line := range strings.Split(string(sums), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			if len(f[0]) != 64 {
				break
			}
			if _, err := hex.DecodeString(f[0]); err != nil {
				break
			}
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS has no valid line for %s", name)
}

// download fetches the archive into w while hashing it, and checks the hash against SHA256SUMS, which is fetched
// first: nothing from the archive is looked at before this returns nil.
func (s Source) download(ctx context.Context, v Version, asset string, w io.Writer) error {
	base := downloadBase + "v" + v.String() + "/"
	sums, err := s.fetch(ctx, base+"SHA256SUMS", maxSums, apiTimeout)
	if err != nil {
		return err
	}
	want, err := sumFor(sums, asset)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, archiveTimeout)
	defer cancel()
	resp, err := s.get(ctx, base+asset, maxArchive)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	h := sha256.New()
	if err := copyLimited(io.MultiWriter(w, h), resp.Body, maxArchive); err != nil {
		return fmt.Errorf("%s: %w", asset, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("the checksum of %s does not match SHA256SUMS; nothing was installed", asset)
	}
	return nil
}
