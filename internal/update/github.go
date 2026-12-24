package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	apiBase = "https://api.github.com"
	// SHA256SUMS lists only the command: the installers already out there check
	// the whole of it. The app's zip has a list of its own.
	sumsName = "Tentacles-SHA256SUMS"
)

// Release is the newest published release.
type Release struct {
	Tag   string
	Name  string
	Notes string
	Date  time.Time
	URL   string // the release page
	Asset Asset  // the zip for this Mac
	Sums  Asset  // Tentacles-SHA256SUMS
}

// Asset is one file attached to a release.
type Asset struct {
	ID   int64
	Name string
	Size int64
}

// GitHub reads one public repo's releases over the REST API, without a token. It uses Go's HTTP
// client, which on macOS checks certificates against the system keychain, so a CA installed there
// is trusted.
type GitHub struct {
	Repo, BaseURL string
	Client        *http.Client
	// AssetSuffixes pick the release zip, best first, such as "-darwin-arm64.zip".
	AssetSuffixes []string
}

func newGitHub(repo string) *GitHub {
	g := &GitHub{Repo: repo, BaseURL: apiBase, Client: &http.Client{CheckRedirect: httpsOnly}, AssetSuffixes: assetSuffixes()}
	if v := os.Getenv("UPDATER_REPO"); v != "" {
		g.Repo = v
	}
	return g
}

// httpsOnly follows redirects to any host, as GitHub serves files from one, but
// never off TLS: an ad hoc signature and a sum that came the same way prove
// nothing about where they are from.
func httpsOnly(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" {
		return fmt.Errorf("refused a redirect to %s", req.URL.Scheme)
	}
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	return nil
}

// Latest returns the newest published release that has a zip for this Mac and a SHA256SUMS.
func (g *GitHub) Latest(ctx context.Context) (Release, error) {
	resp, err := g.get(ctx, fmt.Sprintf("%s/repos/%s/releases/latest", g.BaseURL, g.Repo), "application/vnd.github+json")
	if err != nil {
		// GitHub answers 404 both for a repo it hides and for one with no release yet.
		if repo, rerr := g.get(ctx, fmt.Sprintf("%s/repos/%s", g.BaseURL, g.Repo), "application/vnd.github+json"); rerr == nil {
			drain(repo)
			return Release{}, fmt.Errorf("%s has no published release yet.", g.Repo)
		}
		return Release{}, err
	}
	defer resp.Body.Close()
	var body struct {
		Tag         string    `json:"tag_name"`
		Name        string    `json:"name"`
		Body        string    `json:"body"`
		HTMLURL     string    `json:"html_url"`
		PublishedAt time.Time `json:"published_at"`
		Assets      []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil || body.Tag == "" {
		return Release{}, fmt.Errorf("GitHub sent an answer the updater could not read for %s.", g.Repo)
	}
	r := Release{Tag: body.Tag, Name: strings.TrimSpace(body.Name), Notes: strings.TrimSpace(body.Body),
		Date: body.PublishedAt, URL: body.HTMLURL}
	for _, suffix := range g.AssetSuffixes {
		for _, a := range body.Assets {
			if r.Asset.ID == 0 && strings.HasSuffix(a.Name, suffix) {
				r.Asset = Asset{ID: a.ID, Name: a.Name, Size: a.Size}
			}
		}
	}
	for _, a := range body.Assets {
		if a.Name == sumsName {
			r.Sums = Asset{ID: a.ID, Name: a.Name, Size: a.Size}
		}
	}
	if r.Asset.ID == 0 {
		return r, fmt.Errorf("Release %s has no file for this Mac (one ending in %s).", r.Tag, strings.Join(g.AssetSuffixes, " or "))
	}
	if r.Sums.ID == 0 {
		return r, fmt.Errorf("Release %s has no %s, so the download cannot be checked.", r.Tag, sumsName)
	}
	return r, nil
}

// Download passes the asset's bytes to read. The API redirects to GitHub's file host; Go's client
// follows it and drops the Authorization header because the host changes.
func (g *GitHub) Download(ctx context.Context, a Asset, read func(io.Reader) error) error {
	resp, err := g.get(ctx, fmt.Sprintf("%s/repos/%s/releases/assets/%d", g.BaseURL, g.Repo, a.ID), "application/octet-stream")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := read(resp.Body); err != nil {
		return kindError{ErrNetwork, err}
	}
	return nil
}

// get returns only a 200 response.
func (g *GitHub) get(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "release-updater")
	resp, err := g.Client.Do(req)
	if err != nil {
		return nil, kindError{ErrNetwork, fmt.Errorf("Could not reach GitHub: %v", err)}
	}
	if resp.StatusCode != http.StatusOK {
		drain(resp)
		return nil, kindError{ErrNetwork, fmt.Errorf("GitHub answered %s.", resp.Status)}
	}
	return resp, nil
}

func drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
}
