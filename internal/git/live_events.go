package git

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

type LiveActor struct{ Branch, Head, Login, At string }

func liveProvider(origin string) (string, string) {
	u, err := url.Parse(remoteWebBase(origin))
	if err != nil {
		return "", ""
	}
	project := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	if !strings.Contains(project, "/") || strings.Contains(project, "..") {
		return "", ""
	}
	switch u.Host {
	case "github.com":
		return u.Host, "https://api.github.com/repos/" + project + "/events?per_page=100"
	case "gitlab.com":
		return u.Host, "https://gitlab.com/api/v4/projects/" + url.PathEscape(project) + "/events?action=pushed&per_page=100"
	}
	return "", ""
}
func LiveActors(repo, expectedHost, token string) []LiveActor {
	host, endpoint := liveProvider(originURL(repo))
	if host == "" || host != expectedHost {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil
	}
	if token != "" {
		if host == "gitlab.com" {
			req.Header.Set("PRIVATE-TOKEN", token)
		} else {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
	client := *netpolicy.Client("git-host", 0)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil
	}
	return decodeLiveActors(host, io.LimitReader(resp.Body, 6<<20))
}
func decodeLiveActors(host string, r io.Reader) []LiveActor {
	var events []struct {
		Type    string
		Actor   struct{ Login string }
		Payload struct{ Head, Ref string }
		Author  string `json:"author_username"`
		Push    struct {
			To   string `json:"commit_to"`
			Ref  string
			Kind string `json:"ref_type"`
		} `json:"push_data"`
		At string `json:"created_at"`
	}
	if json.NewDecoder(r).Decode(&events) != nil {
		return nil
	}
	var out []LiveActor
	for _, event := range events {
		if host == "github.com" && event.Type == "PushEvent" && strings.HasPrefix(event.Payload.Ref, "refs/heads/") {
			out = append(out, LiveActor{strings.TrimPrefix(event.Payload.Ref, "refs/heads/"), event.Payload.Head, event.Actor.Login, event.At})
		} else if host == "gitlab.com" && event.Push.Kind == "branch" && event.Push.To != "" {
			out = append(out, LiveActor{event.Push.Ref, event.Push.To, event.Author, event.At})
		}
	}
	return out
}
