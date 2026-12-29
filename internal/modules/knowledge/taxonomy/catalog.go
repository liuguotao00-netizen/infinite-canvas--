package taxonomy

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"io"
	"sort"
	"strings"
	"sync"
	"unicode"
)

//go:embed data/*
var embeddedData embed.FS

// Node 是中英文行业品类树中的单个分类节点。
type Node struct {
	ID          string `json:"id"`
	ParentID    string `json:"parentId"`
	RootID      string `json:"rootId"`
	Name        string `json:"name"`
	NameEn      string `json:"nameEn"`
	Path        string `json:"path"`
	PathEn      string `json:"pathEn"`
	Depth       int    `json:"depth"`
	Children    int    `json:"children"`
	Descendants int    `json:"descendants"`
}

// SourceMeta 描述行业品类树的上游版本、许可与规模统计。
type SourceMeta struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	URL     string `json:"url"`
	License string `json:"license"`
	Nodes   int    `json:"nodes"`
	Roots   int    `json:"roots"`
	Leaves  int    `json:"leaves"`
	Level2  int    `json:"level2"`
}

// Match 是单次品类解析或目录浏览的结果（附带最近适用的创作方法与继承范围）。
type Match struct {
	Node             Node     `json:"node"`
	Confidence       string   `json:"confidence,omitempty"`
	MethodAncestorID string   `json:"methodAncestorId"`
	MethodScope      string   `json:"methodScope"`
	Group            string   `json:"group"`
	Playbook         Playbook `json:"playbook"`
}

// Coverage 描述行业品类树与创作方法的覆盖概况。
type Coverage struct {
	Source               SourceMeta `json:"source"`
	IndustryMethods      int        `json:"industryMethods"`
	SpecializedAncestors int        `json:"specializedAncestors"`
	CoverageBoundary     string     `json:"coverageBoundary"`
}

type catalogIndex struct {
	source          SourceMeta
	nodes           []Node
	searchHaystacks []string
	byID            map[string]int
	byTerm          map[string][]string
	byPath          map[string]string
	aliases         map[string]string
	roots           map[string]Playbook
	families        map[string]Playbook
	fallback        Playbook
}

// archtest:immutable 首次按需解码内嵌 MIT 分类树后只读访问，避免服务启动与无关单测阻塞。
var getIndex = sync.OnceValue(mustBuildCatalogIndex)

func normalizeTerm(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

func defaultAliases() map[string]string {
	return map[string]string{
		"精华液": "hb-3-2-9-21", "精华": "hb-3-2-9-21", "洗面奶": "hb-3-2", "护肤": "hb-3-2",
		"马桶": "ha-10-3-6-2", "坐便器": "ha-10-3-6-2", "座便器": "ha-10-3-6-2", "toilet": "ha-10-3-6-2",
		"榨汁机": "hg-11-7-29", "果汁机": "hg-11-7-29", "破壁机": "hg-11-7-17-1", "搅拌机": "hg-11-7-17", "juicer": "hg-11-7-29", "blender": "hg-11-7-17-1",
		"耳机": "el-2-2-7-1", "headphone": "el-2-2-7-1", "奶瓶": "bt-10-16-6", "baby bottle": "bt-10-16-6", "连衣裙": "aa-1-4", "面包": "fb-2-1-3", "bread": "fb-2-1-3",
		"轮胎": "vp-1-4-20-3", "汽车配件": "vp-1", "狗粮": "ap-2-3-3", "猫粮": "ap-2-2-1", "牙刷": "hb-3-12-17", "沙发": "fr-22", "sofa": "fr-22", "咖啡": "fb-1-3",
		"电商商品": "na", "商品": "na", "general": "na", "taxonomy": "na", "办公": "os", "office": "os", "文具": "os-11", "五金": "ha", "hardware": "ha", "工业": "bi", "industrial": "bi", "服务": "se", "service": "se", "软件": "so", "software": "so",
		"母婴": "bt", "maternal": "bt", "baby": "bt", "母婴用品": "bt", "数码": "el", "数码产品": "el", "tech": "el", "食品": "fb", "food": "fb", "食品饮品": "fb",
		"美妆": "hb-3-2", "美妆个护": "hb-3-2", "beauty": "hb-3-2", "保健": "hb", "health": "hb", "家居": "hg", "home": "hg", "家电": "hg-9", "家居家电": "hg-9", "appliance": "hg-9",
		"服饰": "aa", "服饰鞋包": "aa", "apparel": "aa", "fashion": "aa", "宠物": "ap-2", "宠物用品": "ap-2", "pet": "ap-2", "运动户外": "sg", "运动": "sg", "sport": "sg", "户外": "sg-4",
		"珠宝": "aa-6", "jewelry": "aa-6", "手表": "aa-6-11", "watch": "aa-6-11", "园艺": "hg-12", "garden": "hg-12", "灯具": "hg-13", "灯": "hg-13", "lighting": "hg-13", "玩具": "tg-5", "toys": "tg-5", "家具": "fr", "furniture": "fr", "箱包": "lb", "luggage": "lb", "相机": "co-2", "camera": "co-2", "电脑": "el-6", "computer": "el-6", "笔记本电脑": "el-6-6",
	}
}

func mustBuildCatalogIndex() *catalogIndex {
	rawMeta, err := embeddedData.ReadFile("data/source.json")
	if err != nil {
		panic(err)
	}
	var meta SourceMeta
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		panic(err)
	}
	rawGz, err := embeddedData.ReadFile("data/categories.json.gz")
	if err != nil {
		panic(err)
	}
	gzReader, err := gzip.NewReader(bytes.NewReader(rawGz))
	if err != nil {
		panic(err)
	}
	rawJSON, err := io.ReadAll(gzReader)
	_ = gzReader.Close()
	if err != nil {
		panic(err)
	}
	var rows [][4]string
	if err := json.Unmarshal(rawJSON, &rows); err != nil {
		panic(err)
	}

	idx := &catalogIndex{
		source:   meta,
		nodes:    make([]Node, 0, len(rows)),
		byID:     make(map[string]int, len(rows)),
		byTerm:   make(map[string][]string, len(rows)*2),
		byPath:   make(map[string]string, len(rows)*2),
		aliases:  defaultAliases(),
		roots:    make(map[string]Playbook, 32),
		families: make(map[string]Playbook, 32),
	}

	for _, p := range RootPlaybooks() {
		idx.roots[p.ID] = p
		if p.ID == "na" {
			idx.fallback = p
		}
		if _, ok := idx.aliases[p.Group]; !ok {
			idx.aliases[p.Group] = p.ID
		}
	}
	for _, p := range FamilyPlaybooks() {
		idx.families[p.ID] = p
	}

	for _, row := range rows {
		idx.byID[row[0]] = len(idx.nodes)
		idx.nodes = append(idx.nodes, Node{ID: row[0], ParentID: row[1], Name: row[2], NameEn: row[3]})
	}

	var complete func(int)
	complete = func(i int) {
		if idx.nodes[i].Depth > 0 {
			return
		}
		n := &idx.nodes[i]
		if n.ParentID == "" {
			n.Depth = 1
			n.RootID = n.ID
			n.Path = n.Name
			n.PathEn = n.NameEn
			return
		}
		p, ok := idx.byID[n.ParentID]
		if !ok {
			panic("taxonomy parent missing: " + n.ParentID)
		}
		complete(p)
		n.Depth = idx.nodes[p].Depth + 1
		n.RootID = idx.nodes[p].RootID
		n.Path = idx.nodes[p].Path + " > " + n.Name
		n.PathEn = idx.nodes[p].PathEn + " > " + n.NameEn
	}
	for i := range idx.nodes {
		complete(i)
	}

	idx.searchHaystacks = make([]string, len(idx.nodes))
	for i := range idx.nodes {
		n := idx.nodes[i]
		idx.searchHaystacks[i] = normalizeTerm(n.Path + " " + n.PathEn)
		if n.ParentID != "" {
			idx.nodes[idx.byID[n.ParentID]].Children++
		}
		for _, label := range []string{n.Name, n.NameEn} {
			parts := append([]string{label}, strings.FieldsFunc(label, func(r rune) bool { return r == '/' || r == '、' })...)
			for _, term := range parts {
				term = normalizeTerm(term)
				if len([]rune(term)) < 2 {
					continue
				}
				idx.byTerm[term] = append(idx.byTerm[term], n.ID)
				if strings.HasSuffix(term, "s") && !strings.HasSuffix(term, "ss") && len(term) > 4 {
					singular := strings.TrimSuffix(term, "s")
					idx.byTerm[singular] = append(idx.byTerm[singular], n.ID)
				}
			}
		}
		idx.byPath[normalizeTerm(n.Path)] = n.ID
		idx.byPath[normalizeTerm(n.PathEn)] = n.ID
	}

	for _, n := range idx.nodes {
		for id := n.ParentID; id != ""; id = idx.nodes[idx.byID[id]].ParentID {
			idx.nodes[idx.byID[id]].Descendants++
		}
	}
	return idx
}

// Metadata 返回分类树上游元数据。
func Metadata() SourceMeta {
	return getIndex().source
}

// CoverageStats 返回行业品类覆盖率摘要。
func CoverageStats() Coverage {
	idx := getIndex()
	return Coverage{
		Source:               idx.source,
		IndustryMethods:      len(idx.roots),
		SpecializedAncestors: len(idx.families),
		CoverageBoundary:     "分类目录完整覆盖 64,292 个中英文节点；子品类按最近祖先继承细分创作方法，仅用于视觉创作路由，不证明具体商品规格。",
	}
}

// Lookup 按分类 ID 查询节点。
func Lookup(id string) (Node, bool) {
	idx := getIndex()
	i, ok := idx.byID[strings.TrimSpace(id)]
	if !ok {
		return Node{}, false
	}
	return idx.nodes[i], true
}

// Lineage 返回从当前节点向上直至顶级行业的祖先链。
func Lineage(id string) []Node {
	var result []Node
	for cur := strings.TrimSpace(id); cur != ""; {
		n, ok := Lookup(cur)
		if !ok {
			break
		}
		result = append(result, n)
		cur = n.ParentID
	}
	return result
}

// Method 按最近细分祖先优先、否则顶级行业兜底的规则返回节点适用的视觉创作方法。
func Method(node Node) Match {
	idx := getIndex()
	p := idx.fallback
	if root, ok := idx.roots[node.RootID]; ok {
		p = root
	}
	for _, anc := range Lineage(node.ID) {
		if family, ok := idx.families[anc.ID]; ok {
			p = family
			break
		}
	}
	scope := "inherited"
	if p.ID == node.ID {
		scope = "specific"
	}
	return Match{
		Node:             node,
		MethodAncestorID: p.ID,
		MethodScope:      scope,
		Group:            p.Group,
		Playbook:         p,
	}
}

// Resolve 根据中英文文本、路径或分类 ID 解析最精确的行业品类节点与创作方法。
func Resolve(text string) Match {
	clean := normalizeTerm(text)
	if clean == "" {
		n, _ := Lookup("na")
		m := Method(n)
		m.Confidence = "unclassified"
		return m
	}
	if n, ok := Lookup(strings.TrimPrefix(clean, "gid://shopify/taxonomycategory/")); ok {
		m := Method(n)
		m.Confidence = "explicit_id"
		return m
	}
	idx := getIndex()
	if id, ok := idx.byPath[clean]; ok {
		n, _ := Lookup(id)
		m := Method(n)
		m.Confidence = "exact_path"
		return m
	}
	if id, ok := idx.aliases[clean]; ok {
		n, _ := Lookup(id)
		m := Method(n)
		m.Confidence = "alias"
		return m
	}

	terms := map[string]bool{clean: true}
	for _, chunk := range strings.FieldsFunc(clean, func(r rune) bool { return !unicode.Is(unicode.Han, r) }) {
		runes := []rune(chunk)
		for start := range runes {
			for size := 2; size <= 24 && start+size <= len(runes); size++ {
				terms[string(runes[start:start+size])] = true
			}
		}
	}
	words := strings.FieldsFunc(clean, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '&' && r != '-'
	})
	for start := range words {
		for size := 1; size <= 8 && start+size <= len(words); size++ {
			terms[strings.Join(words[start:start+size], " ")] = true
		}
	}

	rootSignals := map[string][]string{
		"ap": {"宠物", "猫", "狗", "犬"},
		"bi": {"工业", "混凝土", "实验室"},
		"vp": {"汽车", "车载", "车辆"},
		"ha": {"五金"},
		"so": {"软件", "云服务"},
		"se": {"服务"},
		"os": {"办公", "文具"},
	}

	bestID := "na"
	bestScore := 0
	for term := range terms {
		ids := idx.byTerm[term]
		if aliasID, ok := idx.aliases[term]; ok {
			ids = append(append([]string(nil), ids...), aliasID)
		}
		for _, id := range ids {
			score := len([]rune(term)) * 20
			if term == clean {
				score += 1000
			}
			if aliasID, ok := idx.aliases[term]; ok && aliasID == id {
				score += 5
			}
			n, _ := Lookup(id)
			if signals, ok := rootSignals[n.RootID]; ok {
				for _, sig := range signals {
					if strings.Contains(clean, sig) {
						score += 20
						break
					}
				}
			}
			if n.RootID == "so" && strings.HasSuffix(clean, "软件") {
				score += 60
			}
			if n.RootID == "se" && strings.HasSuffix(clean, "服务") {
				score += 60
			}
			for _, ancestor := range Lineage(id) {
				if strings.Contains(clean, normalizeTerm(ancestor.Name)) || strings.Contains(clean, normalizeTerm(ancestor.NameEn)) {
					score += 5
				}
			}
			if score > bestScore || (score == bestScore && id < bestID) {
				bestScore, bestID = score, id
			}
		}
	}
	n, _ := Lookup(bestID)
	m := Method(n)
	m.Confidence = "name_match"
	if bestID == "na" {
		m.Confidence = "unclassified"
	}
	return m
}

// Browse 按父节点逐层钻取或按关键词搜索行业品类并分页返回。
func Browse(parent, query string, page, limit int) ([]Match, int) {
	idx := getIndex()
	cleanParent := strings.TrimSpace(parent)
	cleanQuery := normalizeTerm(query)
	parentNode, hasParent := Lookup(cleanParent)

	var matched []Match
	for i, n := range idx.nodes {
		if cleanQuery == "" && n.ParentID != cleanParent {
			continue
		}
		if cleanQuery != "" && !strings.Contains(idx.searchHaystacks[i], cleanQuery) && strings.ToLower(n.ID) != cleanQuery {
			continue
		}
		if cleanQuery != "" && cleanParent != "" && (!hasParent || !strings.HasPrefix(n.PathEn, parentNode.PathEn+" > ")) {
			continue
		}
		matched = append(matched, Method(n))
	}
	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].Node.Depth != matched[j].Node.Depth {
			return matched[i].Node.Depth < matched[j].Node.Depth
		}
		return matched[i].Node.ID < matched[j].Node.ID
	})

	total := len(matched)
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 40
	}
	if limit > 100 {
		limit = 100
	}
	start := (page - 1) * limit
	if start >= total {
		return []Match{}, total
	}
	end := start + limit
	if end > total {
		end = total
	}
	return matched[start:end], total
}

// FormatGuidance 将解析命中的行业品类与细分创作方法格式化为给 Agent 的结构化指导语。
func FormatGuidance(m Match) string {
	p := m.Playbook
	return "行业品类路径：" + m.Node.Path + "（" + m.Node.PathEn + "，ID=" + m.Node.ID + "）。" +
		"场景候选：" + p.Scene + "；观察重点：" + p.Focus + "；字体：" + p.Typography + "；版式：" + p.Layout + "；叙事：" + p.Story +
		"。仅作视觉创作路由，严禁据此虚构具体商品规格或功能。"
}
