package rules

import (
	"math"
	"slices"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/dlclark/regexp2"
)

type Zone string

const (
	ZoneTitle  Zone = "title"
	ZoneSkills Zone = "skills"
	ZoneText   Zone = "text"
)

var ZoneWeight = map[Zone]float64{ZoneTitle: 3, ZoneSkills: 1.5, ZoneText: 0.5}

const (
	titlePositionBonus = 0.15
	titleContextFactor = 0.5

	RootMin    = 1.5
	ChildMin   = 0.5
	Margin     = 1.5
	MultiShare = 0.75
)

var titleContext = regexp2.MustCompile(`,|\s\|\s|(?<![\p{L}])(?:в|во|для|in|for)\s+(?:команд|отдел|направлени|проект|групп|стартап|team|squad)`, regexp2.None)

type Hit struct {
	Concept string
	Zone    Zone
	Text    string
	Start   int
}

type Scores struct {
	Total  map[string]float64
	Title  map[string]float64
	Strong map[string]float64

	Roles map[string]bool

	MultiRole bool
}

type Analysis struct {
	Hits   []Hit
	Scores Scores
}

type Input struct {
	Title  string
	Skills []string
	Text   string
}

var pureLeaves = func() map[string]bool {
	m := map[string]bool{}
	for _, c := range Concepts {
		if c.Pure {
			for _, w := range c.Tags {
				m[w.Path] = true
			}
		}
	}
	return m
}()

type Match struct {
	Concept    string
	Start, End int
}

func FindConcepts(text string) []Match {
	var all []Match
	for _, c := range Concepts {
		for _, p := range c.patterns {
			m, _ := p.FindStringMatch(text)
			for m != nil {
				if m.Length > 0 {
					all = append(all, Match{Concept: c.ID, Start: m.Index, End: m.Index + m.Length})
				}
				m, _ = p.FindNextMatch(m)
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		li, lj := all[i].End-all[i].Start, all[j].End-all[j].Start
		if li != lj {
			return li > lj
		}
		return all[i].Start < all[j].Start
	})
	var taken []Match
	for _, m := range all {
		overlaps := false
		for _, t := range taken {
			if m.Start < t.End && t.Start < m.End {
				overlaps = true
				break
			}
		}
		if !overlaps {
			taken = append(taken, m)
		}
	}
	sort.SliceStable(taken, func(i, j int) bool { return taken[i].Start < taken[j].Start })
	return taken
}

func utf16Offsets(rs []rune) []int {
	out := make([]int, len(rs)+1)
	for i, r := range rs {
		out[i+1] = out[i] + utf16.RuneLen(r)
	}
	return out
}

type roleHit struct {
	domain  string
	tier    int
	segment int
	paren   bool
	yields  []string
}

func Analyze(in Input) Analysis {
	title := Normalize(in.Title)
	var skills []string
	for _, s := range SplitSkills(in.Skills) {
		skills = append(skills, Normalize(s))
	}
	text := Normalize(in.Text)

	scores := Scores{Total: map[string]float64{}, Title: map[string]float64{}, Strong: map[string]float64{}, Roles: map[string]bool{}}
	contextAt := -1
	if m, _ := titleContext.FindStringMatch(title); m != nil {
		contextAt = m.Index
	}
	var roleHits []roleHit
	var hits []Hit

	counted := map[string][]string{}

	score := func(zone Zone, source string, matches []Match) {
		rs := []rune(source)
		offsets := utf16Offsets(rs)
		length := max(offsets[len(rs)], 1)
		for _, m := range matches {
			phrase := string(rs[m.Start:m.End])
			hits = append(hits, Hit{Concept: m.Concept, Zone: zone, Text: phrase, Start: m.Start})

			key := string(zone) + ":" + m.Concept
			limit := 1
			if zone == ZoneText {
				limit = 2
			}
			if slices.Contains(counted[key], phrase) || len(counted[key]) >= limit {
				continue
			}
			counted[key] = append(counted[key], phrase)
			concept := byID[m.Concept]
			if concept.Pure {
				continue
			}

			inRole := zone == ZoneTitle && (contextAt < 0 || m.Start < contextAt || concept.Tier == 0)
			position := 1.0
			switch {
			case inRole:
				position = 1 + float64(titlePositionBonus*(1-float64(offsets[m.Start])/float64(length)))
			case zone == ZoneTitle:
				position = titleContextFactor
			}
			for _, w := range concept.Tags {
				value := float64(w.Value * ZoneWeight[zone] * position)
				scores.Total[w.Path] += value
				if inRole {
					scores.Title[w.Path] += value
				}
				if zone != ZoneText {
					scores.Strong[w.Path] += value
				}
				if inRole && concept.Tier != 0 {
					segment, paren := titlePlace(rs, m.Start)
					domain, _, _ := strings.Cut(w.Path, "/")
					roleHits = append(roleHits, roleHit{domain: domain, tier: concept.Tier, segment: segment, paren: paren, yields: concept.YieldsTo})
				}
			}
		}
	}

	score(ZoneTitle, title, FindConcepts(title))
	for _, skill := range skills {
		score(ZoneSkills, skill, FindConcepts(skill))
	}
	score(ZoneText, text, FindConcepts(text))
	scores.MultiRole = pickRoles(roleHits, scores.Roles)

	return Analysis{Hits: hits, Scores: scores}
}

func titlePlace(title []rune, at int) (segment int, paren bool) {
	depth := 0
	for _, ch := range title[:at] {
		switch {
		case ch == '(' || ch == '[':
			depth++
		case (ch == ')' || ch == ']') && depth > 0:
			depth--
		case ch == '/' && depth == 0:
			segment++
		}
	}
	return segment, depth > 0
}

func pickRoles(all []roleHit, roles map[string]bool) bool {
	var hits []roleHit
	for _, h := range all {
		yields := slices.ContainsFunc(h.yields, func(d string) bool {
			return slices.ContainsFunc(all, func(o roleHit) bool { return o.domain == d })
		})
		if !yields {
			hits = append(hits, h)
		}
	}
	var main []roleHit
	for _, h := range hits {
		if !h.paren {
			main = append(main, h)
		}
	}
	pool := hits
	if len(main) > 0 {
		pool = main
	}
	best := map[int]int{}
	for _, h := range pool {
		best[h.segment] = max(best[h.segment], h.tier)
	}
	segments := map[int]bool{}
	for _, h := range pool {
		if h.tier != best[h.segment] {
			continue
		}
		roles[h.domain] = true
		segments[h.segment] = true
	}
	if roles["backend"] && roles["frontend"] {
		roles["fullstack"] = true
	}
	return len(segments) > 1 && len(roles) > 1
}

func Attributes(a Analysis) [][]string {
	var order []string
	seen := map[string]bool{}
	add := func(path string) {
		if !seen[path] {
			seen[path] = true
			order = append(order, path)
		}
	}
	for _, hit := range a.Hits {
		c := byID[hit.Concept]
		if c.Attribute == "" || hit.Zone == ZoneText {
			continue
		}
		if c.Attribute == "title" && hit.Zone != ZoneTitle {
			continue
		}
		if c.AttributeAs != nil {
			for _, p := range c.AttributeAs {
				add(p)
			}
		} else {
			for _, w := range c.Tags {
				add(w.Path)
			}
		}
	}
	for _, path := range fullstackStacks(a) {
		add(strings.Join(path, "/"))
	}
	out := make([][]string, len(order))
	for i, p := range order {
		out[i] = strings.Split(p, "/")
	}
	return out
}

func fullstackStacks(a Analysis) [][]string {
	d := Decide(a, nil)
	if d.Kind != Pick || !slices.ContainsFunc(d.Picks, func(p Choice) bool { return p.Key == "fullstack" }) {
		return nil
	}
	var out [][]string
	for _, side := range []string{"backend", "frontend"} {
		for _, n := range ChildrenAt([]string{side}) {
			path := []string{side, n.Key}
			if own(a.Scores.Strong, path) > 0 {
				out = append(out, path)
			}
		}
	}
	return out
}

func DropAncestors(paths []string) []string {
	var unique []string
	for _, p := range paths {
		if !slices.Contains(unique, p) {
			unique = append(unique, p)
		}
	}
	var out []string
	for _, p := range unique {
		if !slices.ContainsFunc(unique, func(q string) bool { return q != p && strings.HasPrefix(q, p+"/") }) {
			out = append(out, p)
		}
	}
	return out
}

func own(m map[string]float64, path []string) float64 { return m[strings.Join(path, "/")] }

func branchScore(m map[string]float64, path []string) float64 {
	best := 0.0
	for _, n := range ChildrenAt(path) {
		best = math.Max(best, branchScore(m, append(slices.Clip(path), n.Key)))
	}
	return own(m, path) + best
}

type Candidate struct {
	Key    string
	Score  float64
	Title  float64
	Strong float64
}

type Kind int

const (
	Pick Kind = iota
	Ask
	Stop
	NotIT
)

type Choice struct {
	Key        string
	Confidence float64
}

type Decision struct {
	Kind       Kind
	Picks      []Choice
	Candidates []string
	Reason     string
}

func candidates(a Analysis, path []string) []*Candidate {
	children := ChildrenAt(path)
	if children == nil {
		return nil
	}
	var list []*Candidate
	for _, n := range children {
		p := append(slices.Clip(path), n.Key)
		if pureLeaves[strings.Join(p, "/")] {
			continue
		}
		list = append(list, &Candidate{
			Key:    n.Key,
			Score:  branchScore(a.Scores.Total, p),
			Title:  branchScore(a.Scores.Title, p),
			Strong: branchScore(a.Scores.Strong, p),
		})
	}
	byScore := func(l []*Candidate) []*Candidate {
		sort.SliceStable(l, func(i, j int) bool { return l[i].Score > l[j].Score })
		return l
	}
	if len(path) == 0 {
		synthesizeFullstack(list)

		if len(a.Scores.Roles) > 0 {
			var roles []*Candidate
			for _, c := range list {
				if a.Scores.Roles[c.Key] {
					roles = append(roles, c)
				}
			}
			return byScore(roles)
		}
	}
	return byScore(list)
}

func synthesizeFullstack(list []*Candidate) {
	get := func(key string) *Candidate {
		for _, c := range list {
			if c.Key == key {
				return c
			}
		}
		panic("rules: нет ветки " + key)
	}
	back, front, full := get("backend"), get("frontend"), get("fullstack")

	if full.Title >= ZoneWeight[ZoneTitle]*0.8 {
		lead := back
		if front.Score > back.Score {
			lead = front
		}
		full.Score = math.Max(full.Score, lead.Score) + 0.25
		full.Title = math.Max(full.Title, lead.Title)
		back.Score = math.Min(back.Score, full.Score/Margin)
		front.Score = math.Min(front.Score, full.Score/Margin)
		return
	}
	if back.Strong < 1 || front.Strong < 1 {
		return
	}
	if math.Min(back.Score, front.Score)/math.Max(back.Score, front.Score) < 0.6 {
		return
	}
	lead := front
	if back.Score >= front.Score {
		lead = back
	}
	full.Score = math.Max(full.Score, lead.Score+0.25)
	full.Title = math.Max(full.Title, math.Min(back.Title, front.Title))
	full.Strong = math.Max(full.Strong, lead.Strong)
}

func confidence(top, second, min float64) float64 {
	margin := 1.0
	if second > 0 {
		margin = 1 - second/top
	}
	strength := math.Min(1, top/(min*2))
	return round3(math.Min(0.97, 0.55+float64(0.42*margin*strength)))
}

func round3(x float64) float64 { return math.Floor(float64(x*1000)+0.5) / 1000 }

func keys(list []*Candidate) []string {
	out := make([]string, len(list))
	for i, c := range list {
		out[i] = c.Key
	}
	return out
}

func Decide(a Analysis, path []string) Decision {
	root := len(path) == 0
	list := candidates(a, path)
	if len(list) == 0 {
		return Decision{Kind: Stop}
	}

	if root {
		nonIT := a.Scores.Title[NonIT]
		itInTitle := 0.0
		for _, c := range list {
			itInTitle = math.Max(itInTitle, c.Title)
		}
		if nonIT > 0 && nonIT >= itInTitle {
			return Decision{Kind: NotIT}
		}
	}

	fallback := ""
	if !root {
		if n := nodeAt(path); n != nil {
			fallback = n.Fallback
		}
	}
	silent := func(c *Candidate) bool { return c.Strong == 0 && c.Score < ZoneWeight[ZoneText]*2 }
	if fallback != "" && !slices.ContainsFunc(list, func(c *Candidate) bool { return c.Key != fallback && !silent(c) }) {
		conf := 0.6
		for _, c := range list {
			if c.Key == fallback && c.Score >= ChildMin {
				conf = confidence(c.Score, 0, ChildMin)
			}
		}
		return Decision{Kind: Pick, Picks: []Choice{{Key: fallback, Confidence: conf}}}
	}
	top := list[0]
	var second *Candidate
	if len(list) > 1 {
		second = list[1]
	}
	all := keys(list)
	if top.Score == 0 {
		if root {
			return Decision{Kind: Ask, Candidates: all, Reason: "no_evidence"}
		}
		return Decision{Kind: Stop}
	}

	min := ChildMin
	if root {
		min = RootMin
	}

	if top.Score < min || (root && top.Strong == 0) {
		return Decision{Kind: Ask, Candidates: all, Reason: "weak"}
	}

	if !root && top.Strong == 0 && top.Score < 1 {
		if second != nil && second.Score > 0 {
			return Decision{Kind: Ask, Candidates: all, Reason: "weak"}
		}
		return Decision{Kind: Stop}
	}

	strongInTitle := func(c *Candidate) bool { return c.Title >= ZoneWeight[ZoneTitle]*0.8 }

	var close, extra []*Candidate
	for _, c := range list[1:] {
		if c.Score*Margin > top.Score && !(strongInTitle(top) && !strongInTitle(c)) {
			close = append(close, c)
		}
		if c.Title >= top.Title*MultiShare && strongInTitle(c) && strongInTitle(top) {
			extra = append(extra, c)
		}
	}
	var unresolved []*Candidate
	if !(root && a.Scores.MultiRole) {
		for _, c := range close {
			if !slices.Contains(extra, c) {
				unresolved = append(unresolved, c)
			}
		}
	}

	if len(unresolved) > 0 {
		return Decision{Kind: Ask, Candidates: keys(append([]*Candidate{top}, close...)), Reason: "close"}
	}

	covered := map[string]bool{}
	if top.Key == "fullstack" {
		covered["backend"], covered["frontend"] = true, true
	}
	if root && a.Scores.MultiRole {
		for _, c := range list {
			if c != top && c.Score > 0 && !slices.Contains(extra, c) {
				extra = append(extra, c)
			}
		}
	}
	picks := []*Candidate{top}
	for _, c := range extra {
		if !covered[c.Key] {
			picks = append(picks, c)
		}
	}
	runnerUp := 0.0
	for _, c := range list {
		if !slices.Contains(picks, c) {
			runnerUp = c.Score
			break
		}
	}
	out := make([]Choice, len(picks))
	for i, c := range picks {
		out[i] = Choice{Key: c.Key, Confidence: confidence(c.Score, runnerUp, min)}
	}
	return Decision{Kind: Pick, Picks: out}
}
