// Package rag 实现本地参考文件夹的零外部依赖 CJK 2-gram 检索与文档写入。
package rag

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"mfncanvas/bridge/internal/adapters"
)

type SearchArgs struct {
	Query string `json:"query"`
	TopK  int    `json:"topK,omitempty"`
}

type SearchHit struct {
	Title   string  `json:"title"`
	Snippet string  `json:"snippet"`
	Score   float64 `json:"score"`
	Source  string  `json:"source"`
}

type SearchResult struct {
	Provider string      `json:"provider"`
	Query    string      `json:"query"`
	Hits     []SearchHit `json:"hits"`
}

type IngestArgs struct {
	Title   string `json:"title"`
	Content string `json:"content"`
	Folder  string `json:"folder,omitempty"`
}

func Search(ctx context.Context, cfg adapters.RAGConfig, args SearchArgs) (SearchResult, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return SearchResult{}, err
		}
	}
	if cfg.Paused {
		return SearchResult{}, errors.New("本地参考文件夹检索已暂停")
	}
	q := strings.TrimSpace(args.Query)
	if q == "" {
		return SearchResult{}, errors.New("检索关键词 query 不能为空")
	}
	topK := args.TopK
	if topK <= 0 {
		topK = 5
	}
	if topK > 20 {
		topK = 20
	}
	return searchLocalFolders(ctx, cfg.Folders, q, topK)
}

func Ingest(cfg adapters.RAGConfig, args IngestArgs) (map[string]any, error) {
	if cfg.Paused {
		return nil, errors.New("本地参考文件夹检索已暂停")
	}
	if len(cfg.Folders) == 0 {
		return nil, errors.New("未配置本地参考文件夹，无法写入文档")
	}
	title := strings.TrimSpace(args.Title)
	if title == "" {
		return nil, errors.New("文档标题不能为空")
	}
	var b strings.Builder
	for _, r := range title {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	name := strings.Trim(b.String(), "-")
	if name == "" {
		name = fmt.Sprintf("note-%d", time.Now().Unix())
	}
	targetDir := filepath.Clean(cfg.Folders[0])
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, err
	}
	dest := filepath.Join(targetDir, name+".md")
	doc := fmt.Sprintf("# %s\n\n%s\n", title, strings.TrimSpace(args.Content))
	if err := os.WriteFile(dest, []byte(doc), 0o644); err != nil {
		return nil, err
	}
	return map[string]any{"title": title, "stored": true, "bytes": len(doc), "provider": "local_folder"}, nil
}

func tokenize(s string) []string {
	lower := strings.ToLower(s)
	out := make([]string, 0)
	seen := make(map[string]bool)
	for _, part := range strings.FieldsFunc(lower, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if part != "" && !seen[part] {
			seen[part] = true
			out = append(out, part)
		}
	}
	// 同时发射 CJK 2-gram，零外部依赖支持中文剧本与商品规格精准匹配。
	runes := []rune(lower)
	for i := 0; i < len(runes)-1; i++ {
		if unicode.Is(unicode.Han, runes[i]) && unicode.Is(unicode.Han, runes[i+1]) {
			bg := string(runes[i : i+2])
			if !seen[bg] {
				seen[bg] = true
				out = append(out, bg)
			}
		}
	}
	return out
}

func searchLocalFolders(ctx context.Context, dirs []string, query string, topK int) (SearchResult, error) {
	if len(dirs) == 0 {
		return SearchResult{Provider: "local_folder", Query: query, Hits: []SearchHit{}}, nil
	}
	terms := tokenize(query)
	hits := make([]SearchHit, 0)
	for _, dir := range dirs {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return SearchResult{}, err
			}
		}
		if strings.TrimSpace(dir) == "" {
			continue
		}
		walkErr := filepath.WalkDir(filepath.Clean(dir), func(path string, d fs.DirEntry, err error) error {
			if ctx != nil {
				if cerr := ctx.Err(); cerr != nil {
					return cerr
				}
			}
			if err != nil || d == nil || d.IsDir() {
				return nil
			}
			info, infoErr := d.Info()
			if infoErr != nil || info.Size() > 2<<20 {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(info.Name()))
			if ext != ".md" && ext != ".txt" && ext != ".json" && ext != ".srt" {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			text := string(raw)
			lower := strings.ToLower(text)
			score := 0.0
			if strings.Contains(lower, strings.ToLower(query)) {
				score += 5
			}
			firstIdx := -1
			for _, t := range terms {
				idx := strings.Index(lower, t)
				if idx >= 0 {
					score += 1
					if firstIdx < 0 || idx < firstIdx {
						firstIdx = idx
					}
				}
			}
			if score <= 0 {
				return nil
			}
			snippet := text
			if firstIdx >= 0 {
				start := max(0, firstIdx-80)
				end := min(len(text), firstIdx+220)
				snippet = text[start:end]
			}
			if len([]rune(snippet)) > 260 {
				snippet = string([]rune(snippet)[:260]) + "…"
			}
			hits = append(hits, SearchHit{
				Title:   info.Name(),
				Snippet: strings.TrimSpace(snippet),
				Score:   score,
				Source:  "local:" + info.Name(), // 绝不向云端泄露绝对路径
			})
			return nil
		})
		if walkErr != nil {
			return SearchResult{}, walkErr
		}
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if len(hits) > topK {
		hits = hits[:topK]
	}
	return SearchResult{Provider: "local_folder", Query: query, Hits: hits}, nil
}
