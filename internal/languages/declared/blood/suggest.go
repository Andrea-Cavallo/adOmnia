package blood

import (
	"cmp"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// LSP completion item kinds.
const (
	kindMethod     = 2
	kindFunction   = 3
	kindField      = 5
	kindVariable   = 6
	kindClass      = 7
	kindInterface  = 8
	kindModule     = 9
	kindEnum       = 13
	kindKeyword    = 14
	kindEnumMember = 20
	kindConstant   = 21
	kindStruct     = 22
)

// rank sorts the suggestions, nearest first.
type rank int

const (
	rankLocal rank = iota
	rankFile
	rankPackage
	rankDependency
	rankStd
	rankKeyword
)

var rankOf = map[origin]rank{fromFile: rankFile, fromPackage: rankPackage, fromDependency: rankDependency, fromStd: rankStd}

// suggestions collects the items; the first one with a given text wins.
type suggestions struct {
	ranked []rankedItem
	seen   map[string]int // inserted text → index in ranked
}

type rankedItem struct {
	rank   rank
	module bool
	item   lsp.CompletionItem
}

func (s *suggestions) add(at rank, item lsp.CompletionItem) { s.put(rankedItem{rank: at, item: item}) }

func (s *suggestions) put(next rankedItem) {
	text := cmp.Or(next.item.InsertText, next.item.Label)
	if previous, ok := s.seen[text]; ok {
		// A definition says more than the namespace with its name.
		if s.ranked[previous].module && !next.module {
			s.ranked[previous] = next
		}
		return
	}
	if s.seen == nil {
		s.seen = map[string]int{}
	}
	s.seen[text] = len(s.ranked)
	s.ranked = append(s.ranked, next)
}

func (s *suggestions) module(at rank, name, full string) {
	s.put(rankedItem{rank: at, module: true, item: lsp.CompletionItem{Label: name, Kind: kindModule, Detail: "namespace " + full}})
}

func (s *suggestions) definition(at rank, name string, item *definition) {
	s.add(at, lsp.CompletionItem{Label: name, Kind: kindOf(item.Kind), Detail: item.Signature, Documentation: documentation(item.Doc)})
}

// qualified suggests a name of another namespace: typing its last part inserts the full path, as Blood has no
// imports.
func (s *suggestions) qualified(at rank, short string, item *definition) {
	s.add(at, lsp.CompletionItem{Label: item.Name, FilterText: short, Kind: kindOf(item.Kind), Detail: item.Signature, Documentation: documentation(item.Doc)})
}

func (s *suggestions) method(at rank, name string, item *definition) {
	s.add(at, lsp.CompletionItem{Label: name, Kind: kindMethod, Detail: item.Signature, Documentation: documentation(item.Doc)})
}

func (s *suggestions) member(at rank, kind int, item member) {
	s.add(at, lsp.CompletionItem{Label: item.Name, Kind: kind, Detail: item.Signature, Documentation: documentation(item.Doc)})
}

// items returns the suggestions that match what is typed: those that start with it, then the others, each group
// nearest first. The host keeps the first ones of a long list, and the editor sorts them by SortText.
func (s *suggestions) items(typed string) []lsp.CompletionItem {
	matching := slices.DeleteFunc(s.ranked, func(next rankedItem) bool {
		return !matches(typed, cmp.Or(next.item.FilterText, next.item.Label))
	})
	lower := strings.ToLower(typed)
	group := func(next rankedItem) int {
		if strings.HasPrefix(strings.ToLower(cmp.Or(next.item.FilterText, next.item.Label)), lower) {
			return 0
		}
		return 1
	}
	slices.SortFunc(matching, func(a, b rankedItem) int {
		return cmp.Or(cmp.Compare(group(a), group(b)), cmp.Compare(a.rank, b.rank), cmp.Compare(strings.ToLower(a.item.Label), strings.ToLower(b.item.Label)), cmp.Compare(a.item.Label, b.item.Label))
	})
	items := make([]lsp.CompletionItem, len(matching))
	for i, next := range matching {
		items[i] = next.item
		items[i].SortText = strconv.Itoa(int(next.rank)) + strings.ToLower(next.item.Label)
	}
	return items
}

// matches is the editor's own fuzzy rule, loosely: the typed letters appear in the name in the same order.
func matches(typed, name string) bool {
	typed, name = strings.ToLower(typed), strings.ToLower(name)
	for i := range len(typed) {
		at := strings.IndexByte(name, typed[i])
		if at < 0 {
			return false
		}
		name = name[at+1:]
	}
	return true
}

func kindOf(keyword string) int {
	switch keyword {
	case "fn":
		return kindFunction
	case "struct":
		return kindStruct
	case "enum":
		return kindEnum
	case "const":
		return kindConstant
	case "trait", "service":
		return kindInterface
	}
	return kindClass
}

func documentation(text string) jsonv1.RawMessage {
	if text == "" {
		return nil
	}
	encoded, err := json.Marshal(text)
	if err != nil {
		return nil // not valid UTF-8: the name is still useful
	}
	return encoded
}
