package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// The part of the word database that the game reads.
const wordsSchema = `
CREATE TABLE words (id bigint PRIMARY KEY, text text NOT NULL, level smallint, state text NOT NULL DEFAULT 'active');
CREATE TABLE sets (id text PRIMARY KEY, lang text NOT NULL, name text NOT NULL, adult boolean NOT NULL DEFAULT false, position smallint NOT NULL DEFAULT 50, state text NOT NULL DEFAULT 'active');
CREATE TABLE set_words (set_id text, word_id bigint);
CREATE TABLE tag_kinds (id bigint, limit_on_field boolean);
CREATE TABLE tags (id bigint, kind_id bigint, adult boolean NOT NULL DEFAULT false);
CREATE TABLE word_tags (word_id bigint, tag_id bigint);
CREATE TABLE similar_words (group_id bigint, word_id bigint);
INSERT INTO words SELECT i, 'слово' || i, 1 + i % 3 FROM generate_series(1, 60) i;
UPDATE words SET level = NULL WHERE id = 1; UPDATE words SET state = 'draft' WHERE id = 2; UPDATE words SET text = 'Ёж' WHERE id = 3; UPDATE words SET text = 'еж' WHERE id = 4;
INSERT INTO sets VALUES ('late', 'ru', 'A', false, 20, 'active'), ('early', 'ru', 'B', true, -5, 'active'), ('small', 'ru', 'C', false, 50, 'active'), ('off', 'ru', 'D', false, 1, 'hidden');
INSERT INTO set_words SELECT s, i FROM generate_series(1, 60) i, unnest(ARRAY['late', 'early', 'off']) s WHERE s <> 'early' OR i > 30;
INSERT INTO set_words SELECT 'small', i FROM generate_series(1, 8) i;
INSERT INTO tag_kinds VALUES (1, true), (2, false); INSERT INTO tags VALUES (10, 1, false), (11, 1, false), (20, 2, false), (21, 2, true);
INSERT INTO word_tags VALUES (5, 10), (5, 11), (5, 20), (6, 20), (6, 21), (40, 21); INSERT INTO similar_words VALUES (7, 5), (7, 6), (8, 5);`

// TestWordsDatabase needs an empty database: TEST_WORDS_DB=postgres://…
func TestWordsDatabase(t *testing.T) {
	url := os.Getenv("TEST_WORDS_DB")
	if url == "" {
		t.Skip("TEST_WORDS_DB is not set")
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	config, err := wordsConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(context.Background())
	exec := func(sql string) {
		t.Helper()
		if _, err := admin.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("no ", what)
			}
		}
	}
	exec("DROP SCHEMA public CASCADE; CREATE SCHEMA public;" + wordsSchema)

	files := testLibrary(t, 60) // the word set "test" and the pictures "pics"
	hub := newHub(files)
	server := httptest.NewServer(hub.handler())
	defer server.Close()
	room := hub.rooms[createRoom(t, browser(), server.URL, `{"sets":["test"]}`)]
	password := filepath.Join(t.TempDir(), "password") // it comes later than the first try
	time.AfterFunc(300*time.Millisecond, func() { os.WriteFile(password, []byte(config.Password+"\n"), 0o600) })
	go hub.followWords(ctx, config, password, files)
	until("words of the database", func() bool { return hub.lib.Load().byID["late"] != nil })

	lib := hub.lib.Load()
	var ids []string
	for _, s := range lib.sets {
		ids = append(ids, s.ID)
	}
	if fmt.Sprint(ids) != "[pics early late]" {
		t.Fatal(ids)
	}
	late := lib.byID["late"]
	if late.Size != 58 || late.Lang != "ru" || late.Adult || !lib.byID["early"].Adult || !late.Themes || late.Levels["easy"]+late.Levels["normal"]+late.Levels["hard"] != 57 {
		t.Fatalf("%+v", late) // without the draft and the second spelling of one word
	}
	if late.AdultWords != 2 || lib.byID["early"].AdultWords != 1 {
		t.Fatal(late.AdultWords)
	}
	for _, it := range late.items {
		if it.adult != (it.text == "слово6" || it.text == "слово40") {
			t.Fatalf("%+v", it)
		}
		if it.text == "слово5" && (it.level != 3 || !slices.Equal(it.themes, []string{"10", "11"}) || len(it.similar) != 2) || it.text == "слово6" && it.themes != nil {
			t.Fatalf("%+v", it)
		}
	}
	sets := func() []string { // the room was made before
		room.mu.Lock()
		defer room.mu.Unlock()
		return room.settings.Sets
	}
	if got := sets(); fmt.Sprint(got) != "[early]" || room.pool != 30 {
		t.Fatal(got, room.pool)
	}

	// a change without and with a message
	number := lib.id
	exec("UPDATE words SET text = 'новое' WHERE id = 60")
	time.Sleep(100 * time.Millisecond)
	if hub.lib.Load().id != number {
		t.Fatal("read again without a message")
	}
	for range 5 {
		exec("NOTIFY words")
	}
	until("new word", func() bool {
		return slices.ContainsFunc(hub.lib.Load().byID["late"].items, func(it item) bool { return it.text == "новое" })
	})
	time.Sleep(wordsQuiet + 500*time.Millisecond)
	if n := hub.lib.Load().id; n != number+1 {
		t.Fatal("five messages, reads: ", n-number)
	}
	// a set disappears; a database without sets changes nothing
	exec("UPDATE sets SET state = 'hidden' WHERE id = 'early'; NOTIFY words")
	until("other set", func() bool { return fmt.Sprint(sets()) == "[late]" })
	exec("UPDATE sets SET state = 'hidden'; NOTIFY words")
	time.Sleep(wordsQuiet + 500*time.Millisecond)
	if hub.lib.Load().byID["late"] == nil {
		t.Fatal("the sets are lost")
	}
	// the connection is lost: the sets stay, then the game reads again
	exec("UPDATE sets SET state = 'active'")
	exec("SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE pid <> pg_backend_pid() AND datname = current_database()")
	if hub.lib.Load().byID["late"] == nil {
		t.Fatal("the sets are lost")
	}
	until("new connection", func() bool { return hub.lib.Load().byID["early"] != nil })
}

func TestWordsWithoutDatabase(t *testing.T) {
	config, err := wordsConfig("postgres://x@127.0.0.1:1/x?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	files := testLibrary(t, 60)
	hub := newHub(files)
	ctx, stop := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer stop()
	hub.followWords(ctx, config, "", files) // it must end with the context
	if hub.lib.Load() != files {
		t.Fatal("the sets of the files are lost")
	}
	if _, err := wordsConfig("postgres://x:secret@127.0.0.1:bad/x"); err == nil || err.Error() != "WORDS_DB is not a valid address" {
		t.Fatal(err)
	}
}

func TestNewLibraryInARoom(t *testing.T) {
	x := newTable(t, nil)
	x.r.use(leveled(t)) // it has no set "test"
	if s := x.r.settings.Sets; len(s) != 1 || x.r.lib.byID[s[0]] == nil || x.r.pool == 0 {
		t.Fatal(s, x.r.pool)
	}
	x.ok("rc", Action{Type: "start"})
	cards := x.r.game.cards
	x.r.use(testLibrary(t, 70))
	if !slices.Equal(cards, x.r.game.cards) || x.r.pool != 70 {
		t.Fatal("the running game changed, or the settings did not: ", x.r.pool)
	}
}
