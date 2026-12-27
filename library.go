package main

import (
	"bufio"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode"
)

// Set is one word list or one directory of pictures.
//
//	words/<id>.txt            header lines "# name: …", "# lang: ru", "# adult: yes", "# order: 10", then one word per line
//	pictures/<id>/set.txt     the same header; every .webp .png .jpg file in the directory is a card
type Set struct {
	ID    string   `json:"id"`
	Kind  string   `json:"kind"`
	Name  string   `json:"name"`
	Lang  string   `json:"lang,omitempty"`
	Adult bool     `json:"adult,omitempty"`
	Size  int      `json:"size"`
	Some  []string `json:"some"` // examples
	items []string
	order string
}

// Library holds the sets of all data directories. A later directory replaces a set with the same id.
type Library struct {
	sets []*Set
	byID map[string]*Set
	pics map[string]fs.FS // picture set → its directory
}

const maxWord = 40

// splitWords reads one word (or expression) per line, without empty lines and repeats.
func splitWords(text string) []string {
	var words []string
	seen := map[string]bool{}
	for line := range strings.Lines(text) {
		w := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) && r != '\t' || r == '\u00ad' {
				return -1
			}
			return r
		}, line)), " ")
		if key := normalize(w); w != "" && !strings.HasPrefix(w, "#") && len([]rune(w)) <= maxWord && !seen[key] {
			seen[key] = true
			words = append(words, w)
		}
	}
	return words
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
	l := &Library{byID: map[string]*Set{}, pics: map[string]fs.FS{}}
	add := func(id, kind, meta string, items []string) error {
		h := header(meta)
		if !validID(id) || h["name"] == "" || len(items) < 9 {
			return fmt.Errorf("set %q: needs a simple id, a name and 9 or more cards (it has %d)", id, len(items))
		}
		s := &Set{ID: id, Kind: kind, Name: h["name"], Lang: h["lang"], Adult: h["adult"] == "yes", Size: len(items), items: items, order: h["order"]}
		for i := range 6 {
			s.Some = append(s.Some, items[i*(len(items)-1)/5])
		}
		l.byID[id] = s
		return nil
	}
	for _, dir := range dirs {
		lists, _ := fs.Glob(dir, "words/*.txt")
		for _, file := range lists {
			text, err := fs.ReadFile(dir, file)
			if err != nil {
				return nil, err
			}
			if err := add(strings.TrimSuffix(path.Base(file), ".txt"), "words", string(text), splitWords(string(text))); err != nil {
				return nil, err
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
			var items []string
			entries, _ := fs.ReadDir(sub, ".")
			for _, e := range entries {
				if ext := path.Ext(e.Name()); !e.IsDir() && (ext == ".webp" || ext == ".png" || ext == ".jpg") {
					items = append(items, id+"/"+e.Name())
				}
			}
			if err := add(id, "pictures", string(meta), items); err != nil {
				return nil, err
			}
			l.pics[id] = sub
		}
	}
	for _, s := range l.byID {
		l.sets = append(l.sets, s)
	}
	slices.SortFunc(l.sets, func(a, b *Set) int {
		return strings.Compare(a.Kind+orderKey(a), b.Kind+orderKey(b))
	})
	return l, nil
}

func orderKey(s *Set) string {
	order := s.order
	if order == "" {
		order = "50"
	}
	return order + " " + s.Name + " " + s.ID
}

func (l *Library) first(kind string) *Set {
	for _, s := range l.sets {
		if s.Kind == kind {
			return s
		}
	}
	return nil
}

// pool gives all different cards of the selected sets.
func (l *Library) pool(s Settings) []Card {
	var pool []Card
	seen := map[string]bool{}
	add := func(item string) {
		key := item
		if s.Kind == "words" {
			key = normalize(item)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		if s.Kind == "words" {
			pool = append(pool, Card{Text: item})
		} else {
			pool = append(pool, Card{Image: item})
		}
	}
	for _, id := range s.Sets {
		if set := l.byID[id]; set != nil && set.Kind == s.Kind {
			for _, item := range set.items {
				add(item)
			}
		}
	}
	if s.Kind == "words" {
		for _, w := range splitWords(s.OwnWords) {
			add(w)
		}
	}
	return pool
}
