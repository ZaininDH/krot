package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// GitHubPublisher — публикация файлов в публичный репозиторий через Contents
// API. Токен с правом записи — единственный секрет вне машин (spec §4).
type GitHubPublisher struct {
	token string
	repo  string
	http  *http.Client
}

// NewGitHubPublisher: repo — "owner/name".
func NewGitHubPublisher(token, repo string) *GitHubPublisher {
	return &GitHubPublisher{token: token, repo: repo, http: &http.Client{}}
}

func (p *GitHubPublisher) Publish(path string, body []byte, message, author string) error {
	if p.token == "" || p.repo == "" {
		return fmt.Errorf("нужны KROT_GITHUB_TOKEN и KROT_REPO")
	}
	if !strings.Contains(p.repo, "/") {
		return fmt.Errorf("KROT_REPO = owner/name, пришло %q", p.repo)
	}
	url := fmt.Sprintf("https://api.github.com/repos/%s/contents/%s", p.repo, path)
	sha, err := p.sha(url)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"message": message,
		"content": base64.StdEncoding.EncodeToString(body),
		"author": map[string]string{"name": author, "email": author + "@users.noreply.github.com",
			"login": author},
	}
	if sha != "" {
		payload["sha"] = sha
	}
	out, _ := json.Marshal(payload)
	req, err := http.NewRequest("PUT", url, bytes.NewReader(out))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+p.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := p.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 && resp.StatusCode != 201 {
		return fmt.Errorf("github PUT %s: %d %s", path, resp.StatusCode, firstLine(string(text)))
	}
	return nil
}

// sha — текущая версия файла: PUT без sha создаёт файл, с sha заменяет.
func (p *GitHubPublisher) sha(url string) (string, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "token "+p.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := p.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == 404 {
		return "", nil
	}
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("github GET: %d %s", resp.StatusCode, firstLine(string(text)))
	}
	var doc struct {
		SHA string `json:"sha"`
	}
	if err := json.Unmarshal(text, &doc); err != nil {
		return "", err
	}
	return doc.SHA, nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
