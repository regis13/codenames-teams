package main

import (
	"bufio"
	"fmt"
	"io/fs"
	"iter"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode"
)

// Set is one word list or one directory of pictures.
//
//	words/<id>.txt            header lines "# name: …", "# lang: ru", "# adult: yes", "# order: 10", then one word per line;
//	                          after the word can be a tab and the level (easy, normal, hard), a tab and the themes (a; b),
//	                          a tab and the mark 18+
//	pictures/<id>/set.txt     the same header; every .webp .png .jpg file in the directory is a card
type Set struct {
	ID    string   `json:"id"`
	Kind  string   `json:"kind"`
	Name  string   `json:"name"`
	Lang  string   `json:"lang,omitempty"`
	Adult bool     `json:"adult,omitempty"`
	Size  int      `json:"size"`
	Some  []string `json:"some"` // examples, without words with the mark 18+
	// words for each level (only a set with levels); is there a word with a theme
	Levels map[string]int `json:"levels,omitempty"`
	Themes bool           `json:"themes,omitempty"`
	// words with the mark 18+; Adult is the mark of the whole set and does not change the cards
	AdultWords int `json:"-"`
	items      []item
	order      string
}

// item is a word or the path of a picture.
type item struct {
	text, image string
	key         string // equal for the same card in different sets
	level       int
	adult       bool
	themes      []string
	similar     []int64 // groups of similar words: one word of a group on a field
}

// Library holds the sets of all data directories. A later directory replaces a set with the same id.
type Library struct {
	sets []*Set
	byID map[string]*Set
	pics map[string]fs.FS // picture set → its directory
	id   int64            // another number after each change; the page then reads the sets again
}

const minCards = 9 // of a set

// newSet counts the levels and takes the examples. The items are not empty.
func newSet(s Set, items []item) *Set {
	s.Size, s.items = len(items), items
	mild := slices.DeleteFunc(slices.Clone(items), func(it item) bool { return it.adult })
	for i := range min(6, len(mild)) {
		it := mild[i*(len(mild)-1)/max(1, min(6, len(mild))-1)]
		s.Some = append(s.Some, it.text+it.image)
	}
	for _, it := range items {
		if it.level > 0 {
			if s.Levels == nil {
				s.Levels = map[string]int{}
			}
			s.Levels[levelNames[it.level-1]]++
		}
		s.Themes = s.Themes || len(it.themes) > 0
		if it.adult {
			s.AdultWords++
		}
	}
	return &s
}

// newLibrary puts the sets in their order.
func newLibrary(sets iter.Seq[*Set], pics map[string]fs.FS) *Library {
	l := &Library{byID: map[string]*Set{}, pics: pics}
	for s := range sets {
		l.byID[s.ID] = s
		l.sets = append(l.sets, s)
	}
	slices.SortFunc(l.sets, func(a, b *Set) int {
		return strings.Compare(a.Kind+orderKey(a), b.Kind+orderKey(b))
	})
	return l
}

// withWords gives a library with other word sets and the same pictures.
func (l *Library) withWords(words []*Set) *Library {
	return newLibrary(func(yield func(*Set) bool) {
		for _, s := range l.sets {
			if s.Kind != "words" && !yield(s) {
				return
			}
		}
		for _, s := range words {
			if !yield(s) {
				return
			}
		}
	}, l.pics)
}

const (
	maxWord   = 40
	maxThemes = 20
	adultMark = "18+"
)

func plainWord(line string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\t' || r == '\u00ad' {
			return -1
		}
		return r
	}, line)), " ")
}

// splitWords reads one word (or expression) per line, without empty lines and repeats.
func splitWords(text string) []item {
	var words []item
	seen := map[string]bool{}
	for line := range strings.Lines(text) {
		w := plainWord(line)
		if key := normalize(w); w != "" && !strings.HasPrefix(w, "#") && len([]rune(w)) <= maxWord && !seen[key] {
			seen[key] = true
			words = append(words, item{text: w, key: "|" + key})
		}
	}
	return words
}

// readSet reads the words of a file: word, level, themes and the mark 18+, with a tab between them.
func readSet(text string) ([]item, error) {
	var words []item
	seen := map[string]bool{}
	for line := range strings.Lines(text) {
		word, more, _ := strings.Cut(line, "\t")
		one := splitWords(word)
		if len(one) == 0 || seen[one[0].key] {
			continue
		}
		it := one[0]
		seen[it.key] = true
		level, more, _ := strings.Cut(more, "\t")
		themes, mark, _ := strings.Cut(more, "\t")
		if level = strings.TrimSpace(level); level != "" {
			if it.level = slices.Index(levelNames, level) + 1; it.level == 0 {
				return nil, fmt.Errorf("the word %q has the unknown level %q", it.text, level)
			}
		}
		for t := range strings.SplitSeq(themes, ";") {
			if t = plainWord(t); t != "" && !slices.Contains(it.themes, t) {
				it.themes = append(it.themes, t)
			}
		}
		if mark = strings.TrimSpace(mark); mark != "" && mark != adultMark {
			return nil, fmt.Errorf("the word %q has the unknown mark %q", it.text, mark)
		}
		it.adult = mark != ""
		if len(it.themes) > maxThemes {
			return nil, fmt.Errorf("the word %q has more than %d themes", it.text, maxThemes)
		}
		words = append(words, it)
	}
	return words, nil
}

func header(text string) map[string]string {
	h := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		rest, ok := strings.CutPrefix(sc.Text(), "#")
		if !ok {
			break
		}
		if k, v, ok := strings.Cut(rest, ":"); ok {
			h[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return h
}

func validID(id string) bool {
	return id != "" && len(id) <= 40 && !strings.ContainsFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-')
	})
}

func loadLibrary(dirs ...fs.FS) (*Library, error) {
	sets, pics := map[string]*Set{}, map[string]fs.FS{}
	add := func(id, kind, meta string, items []item) error {
		h := header(meta)
		if !validID(id) || h["name"] == "" || len(items) < minCards {
			return fmt.Errorf("set %q: needs a simple id, a name and %d or more cards (it has %d)", id, minCards, len(items))
		}
		sets[id] = newSet(Set{ID: id, Kind: kind, Name: h["name"], Lang: h["lang"], Adult: h["adult"] == "yes", order: h["order"]}, items)
		return nil
	}
	for _, dir := range dirs {
		lists, _ := fs.Glob(dir, "words/*.txt")
		for _, file := range lists {
			text, err := fs.ReadFile(dir, file)
			if err != nil {
				return nil, err
			}
			items, err := readSet(string(text))
			if err == nil {
				err = add(strings.TrimSuffix(path.Base(file), ".txt"), "words", string(text), items)
			}
			if err != nil {
				return nil, fmt.Errorf("%s: %w", file, err)
			}
		}
		metas, _ := fs.Glob(dir, "pictures/*/set.txt")
		for _, file := range metas {
			meta, err := fs.ReadFile(dir, file)
			if err != nil {
				return nil, err
			}
			id := path.Base(path.Dir(file))
			sub, err := fs.Sub(dir, path.Dir(file))
			if err != nil {
				return nil, err
			}
			var items []item
			entries, _ := fs.ReadDir(sub, ".")
			for _, e := range entries {
				if ext := path.Ext(e.Name()); !e.IsDir() && (ext == ".webp" || ext == ".png" || ext == ".jpg") {
					items = append(items, item{image: id + "/" + e.Name(), key: id + "/" + e.Name()})
				}
			}
			if err := add(id, "pictures", string(meta), items); err != nil {
				return nil, err
			}
			pics[id] = sub
		}
	}
	return newLibrary(maps.Values(sets), pics), nil
}

func orderKey(s *Set) string {
	order := s.order
	if order == "" {
		order = "50"
	}
	return order + " " + s.Name + " " + s.ID
}

// known removes the sets that do not exist now. If no set is left, it gives the first one.
func (l *Library) known(kind string, ids []string) []string {
	if len(ids) == 0 || len(ids) > maxSets {
		return ids
	}
	left := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return l.byID[id] == nil })
	if set := l.first(kind); len(left) == 0 && set != nil {
		left = append(left, set.ID)
	}
	return left
}

func (l *Library) first(kind string) *Set {
	for _, s := range l.sets {
		if s.Kind == kind {
			return s
		}
	}
	return nil
}

// adult gives the words of the selected sets that have the mark 18+ in one of them.
func (l *Library) adult(s Settings) map[string]bool {
	adult := map[string]bool{}
	for _, id := range s.Sets {
		if set := l.byID[id]; set != nil && set.AdultWords > 0 {
			for _, it := range set.items {
				if it.adult {
					adult[it.key] = true
				}
			}
		}
	}
	return adult
}

// pool gives all different cards of the selected sets and levels, and the own words. If a selected set gives a word
// a level, this level is also valid for the same word in a selected set without levels. With NoAdult a word with the mark
// 18+ in one selected set does not come from the other sets either; the own words always stay.
func (l *Library) pool(s Settings) []item {
	var pool []item
	seen, off := map[string]bool{}, map[string]bool{} // off: the level of the word is not selected
	adult := map[string]bool{}
	if s.NoAdult {
		adult = l.adult(s)
	}
	add := func(items []item, leveled bool) {
		for _, it := range items {
			if it.level > 0 != leveled || adult[it.key] {
				continue
			}
			if leveled && !slices.Contains(s.Levels, levelNames[it.level-1]) {
				off[it.key] = true
			} else if !seen[it.key] && (leveled || !off[it.key]) {
				seen[it.key] = true
				pool = append(pool, it)
			}
		}
	}
	for _, leveled := range []bool{true, false} {
		for _, id := range s.Sets {
			if set := l.byID[id]; set != nil && set.Kind == s.Kind {
				add(set.items, leveled)
			}
		}
	}
	if s.Kind == "words" {
		clear(off) // the host wants the own words in any case
		clear(adult)
		add(splitWords(s.OwnWords), false)
	}
	return pool
}
