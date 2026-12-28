package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The word sets can come from a PostgreSQL database: WORDS_DB=postgres://user@host/name, WORDS_DB_PASSWORD_FILE=file.
// Then they replace the word sets of the files. Until the first answer the game has the sets of the files; if the
// database stops later, the game continues with the last sets. The database sends NOTIFY words after each change.

const (
	wordsTimeout = 30 * time.Second
	wordsQuiet   = time.Second     // several changes one after the other make one reload
	wordsPing    = 5 * time.Minute // to notice a lost connection
	maxLibrary   = 500000          // rows
)

func wordsConfig(url string) (*pgx.ConnConfig, error) {
	config, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, errors.New("WORDS_DB is not a valid address") // the text of the error can have the password
	}
	config.ConnectTimeout = wordsTimeout
	return config, nil
}

// readWords reads the active sets and words, all from the same moment.
func readWords(ctx context.Context, conn *pgx.Conn) ([]*Set, error) {
	ctx, cancel := context.WithTimeout(ctx, wordsTimeout)
	defer cancel()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx, `SELECT id, lang::text, name::text, adult, position FROM sets WHERE state = 'active' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	heads, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (s Set, err error) {
		var position int
		err = row.Scan(&s.ID, &s.Lang, &s.Name, &s.Adult, &position)
		s.Kind, s.order = "words", fmt.Sprintf("%05d", position+1<<15) // the order of the numbers is also the order of the texts
		return s, err
	})
	if err != nil {
		return nil, err
	}

	rows, err = tx.Query(ctx, `
		SELECT s.set_id, w.id, w.text::text, coalesce(w.level, 0), t.tags, g.groups,
			w.id IN (SELECT wt.word_id FROM word_tags wt JOIN tags ON tags.id = wt.tag_id WHERE tags.adult)
		FROM set_words s JOIN words w ON w.id = s.word_id AND w.state = 'active'
		LEFT JOIN (SELECT wt.word_id, array_agg(wt.tag_id ORDER BY wt.tag_id) AS tags FROM word_tags wt JOIN tags ON tags.id = wt.tag_id
			JOIN tag_kinds k ON k.id = tags.kind_id AND k.limit_on_field GROUP BY 1) t ON t.word_id = w.id
		LEFT JOIN (SELECT word_id, array_agg(group_id) AS groups FROM similar_words GROUP BY 1) g ON g.word_id = w.id
		ORDER BY w.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items, seen := map[string][]item{}, map[string]map[string]bool{}
	var last int64
	var one item
	for n := 0; rows.Next(); n++ {
		var set, text string
		var id int64
		var level int
		var tags, groups []int64
		var adult bool
		if err := rows.Scan(&set, &id, &text, &level, &tags, &groups, &adult); err != nil {
			return nil, err
		}
		if n >= maxLibrary {
			return nil, errors.New("too many words")
		}
		if id != last { // the same word in the next set shares its memory
			last, one = id, item{}
			if words := splitWords(text); len(words) == 1 && level >= 0 && level <= len(levelNames) {
				one = words[0]
				one.level, one.similar, one.adult = level, groups, adult
				for _, tag := range tags[:min(len(tags), maxThemes)] {
					one.themes = append(one.themes, strconv.FormatInt(tag, 10))
				}
			}
		}
		if one.text == "" || seen[set][one.key] {
			continue
		}
		if seen[set] == nil {
			seen[set] = map[string]bool{}
		}
		seen[set][one.key] = true
		items[set] = append(items[set], one)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var sets []*Set
	for _, head := range heads {
		if cards := items[head.ID]; !validID(head.ID) || len(cards) < minCards {
			log.Printf("words: the set %q has only %d cards and is not shown", head.ID, len(cards))
		} else {
			sets = append(sets, newSet(head, cards))
		}
	}
	if len(sets) == 0 {
		return nil, errors.New("the database has no sets")
	}
	return sets, nil
}

// followWords reads the words now and after each change, until the context ends.
func (h *Hub) followWords(ctx context.Context, config *pgx.ConnConfig, passwordFile string, files *Library) {
	for wait := time.Second; ctx.Err() == nil; wait = min(2*wait, time.Minute) {
		start := time.Now()
		err := h.listenWords(ctx, config, passwordFile, files)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > 10*time.Second {
			wait = time.Second // the connection was good for some time
		}
		log.Printf("words: %v; the game continues with its last sets, next try in %v", err, wait)
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// listenWords works until the connection is lost. It reads the password each time: the file can come or change later.
func (h *Hub) listenWords(ctx context.Context, config *pgx.ConnConfig, passwordFile string, files *Library) error {
	if passwordFile != "" {
		password, err := os.ReadFile(passwordFile)
		if err != nil {
			return err
		}
		config = config.Copy()
		config.Password = strings.TrimSpace(string(password))
	}
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		conn.Close(ctx)
	}()
	listen, cancel := context.WithTimeout(ctx, wordsTimeout)
	_, err = conn.Exec(listen, "LISTEN words") // before the first read: no change can be lost
	cancel()
	if err != nil {
		return err
	}
	for {
		sets, err := readWords(ctx, conn)
		if err != nil {
			return err
		}
		h.use(files.withWords(sets))
		log.Printf("words: %d sets from the database", len(sets))
		if err := nextChange(ctx, conn); err != nil {
			return err
		}
	}
}

func nextChange(ctx context.Context, conn *pgx.Conn) error {
	wait := func(d time.Duration) (bool, error) {
		ctx, cancel := context.WithTimeout(ctx, d)
		defer cancel()
		_, err := conn.WaitForNotification(ctx)
		if err != nil && !conn.IsClosed() && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return false, nil // nothing came in this time
		}
		return err == nil, err
	}
	for {
		came, err := wait(wordsPing)
		if err != nil {
			return err
		}
		if came {
			break
		}
		ping, cancel := context.WithTimeout(ctx, wordsTimeout)
		err = conn.Ping(ping)
		cancel()
		if err != nil {
			return err
		}
	}
	for end := time.Now().Add(10 * wordsQuiet); time.Now().Before(end); { // wait until it is quiet, but not without an end
		if came, err := wait(wordsQuiet); err != nil {
			return err
		} else if !came {
			break
		}
	}
	return nil
}
