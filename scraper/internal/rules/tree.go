package rules

import "strings"

// Node — ветка дерева тегов. Порядок детей важен: при равных баллах побеждает
// ветка, которая стоит раньше.
type Node struct {
	Key      string
	Label    string
	Children []*Node
	// Ребёнок, который выбирается, когда у остальных детей нет ни одного признака.
	Fallback string
}

func leaf(key, label string) *Node { return &Node{Key: key, Label: label} }

const TagRoot = "it"

var Tree = []*Node{
	{Key: "backend", Label: "Backend", Children: []*Node{
		leaf("go", "Go"),
		leaf("python", "Python"),
		leaf("java", "Java"),
		leaf("php", "PHP"),
		leaf("node", "Node.js"),
		leaf("dotnet", "C#/.NET"),
		leaf("cpp", "C/C++"),
		leaf("rust", "Rust"),
		leaf("ruby", "Ruby"),
		leaf("scala", "Scala"),
		leaf("onec", "1С"),
	}},
	{Key: "frontend", Label: "Frontend", Children: []*Node{
		leaf("react", "React"),
		leaf("vue", "Vue"),
		leaf("angular", "Angular"),
	}},
	leaf("fullstack", "Fullstack"),
	{Key: "mobile", Label: "Mobile", Children: []*Node{
		leaf("ios", "iOS"),
		leaf("android", "Android"),
		leaf("crossplatform", "Кроссплатформа"),
	}},
	{Key: "qa", Label: "QA", Fallback: "manual", Children: []*Node{
		leaf("manual", "Ручное тестирование"),
		leaf("automation", "Автотесты"),
	}},
	leaf("devops", "DevOps"),
	leaf("data", "Data Engineering"),
	leaf("database", "Базы данных"),
	leaf("analytics", "Аналитика"),
	{Key: "ai", Label: "AI / ML", Children: []*Node{
		leaf("ml", "ML / Data Science"),
		leaf("llm", "LLM-разработка"),
		leaf("integration", "AI-интеграция"),
		leaf("assisted", "AI-assisted разработка"),
	}},
	leaf("management", "Менеджмент"),
	leaf("lowcode", "Low-code и платформы"),
	leaf("design", "Дизайн"),
	leaf("support", "Поддержка"),
	leaf("security", "Безопасность"),
	leaf("gamedev", "Геймдев"),
	leaf("embedded", "Embedded"),
	leaf("docs", "Техписатели"),
}

func find(level []*Node, key string) *Node {
	for _, n := range level {
		if n.Key == key {
			return n
		}
	}
	return nil
}

// ChildrenAt возвращает детей ветки; nil, если это лист или такой ветки нет.
func ChildrenAt(path []string) []*Node {
	level := Tree
	for _, key := range path {
		n := find(level, key)
		if n == nil {
			return nil
		}
		level = n.Children
	}
	return level
}

func nodeAt(path []string) *Node {
	level := Tree
	var node *Node
	for _, key := range path {
		node = find(level, key)
		if node == nil {
			return nil
		}
		level = node.Children
	}
	return node
}

// LabelFor — подпись тега: «Backend / Go».
func LabelFor(path []string) string {
	var names []string
	level := Tree
	for _, key := range path {
		n := find(level, key)
		if n == nil {
			break
		}
		names = append(names, n.Label)
		level = n.Children
	}
	return strings.Join(names, " / ")
}
