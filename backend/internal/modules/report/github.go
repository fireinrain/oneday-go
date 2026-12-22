package report

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
)

// GitHub 是 GitHub REST API 的最小客户端。
type GitHub struct {
	client  *http.Client
	baseURL string
	repo    string
	branch  string
	token   string
}

// TreeItem 是仓库树中的一个 blob。
type TreeItem struct {
	Path string
	Type string
	Size int64
}

// ErrGitHubNotFound 表示仓库/分支不存在或私有仓库未授权（GitHub 返回 404）。
var ErrGitHubNotFound = errors.New("GitHub API 404")

// NewGitHub 创建客户端；baseURL 为空时使用 https://api.github.com。
func NewGitHub(timeout time.Duration, baseURL, repo, branch, token string) *GitHub {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	if baseURL == "" {
		baseURL = "https://api.github.com"
	}
	if branch == "" {
		branch = "master"
	}
	return &GitHub{
		client:  &http.Client{Timeout: timeout},
		baseURL: strings.TrimSuffix(baseURL, "/"),
		repo:    repo,
		branch:  branch,
		token:   token,
	}
}

// Tree 递归获取仓库树。
func (g *GitHub) Tree(ctx context.Context) ([]TreeItem, error) {
	u := fmt.Sprintf("%s/repos/%s/git/trees/%s?recursive=1", g.baseURL, g.repo, url.PathEscape(g.branch))
	var payload struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
			Size int64  `json:"size"`
		} `json:"tree"`
	}
	status, err := g.getJSON(ctx, u, &payload)
	if err != nil {
		return nil, err
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, ErrGitHubNotFound
	default:
		return nil, fmt.Errorf("GitHub API 错误：%d", status)
	}
	out := make([]TreeItem, 0, len(payload.Tree))
	for _, it := range payload.Tree {
		out = append(out, TreeItem{Path: it.Path, Type: it.Type, Size: it.Size})
	}
	return out, nil
}

// Content 获取文件内容（UTF-8）。
func (g *GitHub) Content(ctx context.Context, path string) (string, error) {
	u := fmt.Sprintf("%s/repos/%s/contents/%s?ref=%s", g.baseURL, g.repo,
		escapePath(path), url.QueryEscape(g.branch))
	var payload struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	status, err := g.getJSON(ctx, u, &payload)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("GitHub 下载失败：%d", status)
	}
	if payload.Encoding == "base64" {
		raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(payload.Content, "\n", ""))
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	return payload.Content, nil
}

func (g *GitHub) getJSON(ctx context.Context, rawURL string, dst any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	req.Header.Set("User-Agent", marketdata.BrowserUA)
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, json.NewDecoder(resp.Body).Decode(dst)
}

// escapePath 保留路径分隔符，只转义各段。
func escapePath(p string) string {
	segments := strings.Split(p, "/")
	for i, seg := range segments {
		segments[i] = url.PathEscape(seg)
	}
	return strings.Join(segments, "/")
}
