# codenames-teams

A browser version of the party game Codenames for friends: two teams, captains, hints and cards with words or pictures.
One Go program, no accounts; a database for the words is optional. The page is in Ukrainian and Russian.

- **Teams:** each player selects a nickname and a team and can change the team until the game starts. One captain per team.
- **Cards open by agreement:** all present players of the team select the same card; after 1.5 seconds it opens.
- **Hints:** "one word + number" or "text + number" (a setting). A word that is on the field is refused.
- **Limit of guesses** (number + 1) and **timer**: each can be changed or switched off.
- **Field:** 5×5, 6×6 or any size from 3×3 to 8×8; the number of coloured cards is automatic or your own.
- **Card sets:** words in several languages, pictures, own words; several sets can be mixed. Cards do not repeat in a room until all were used.
- **Levels and themes:** a set can give each word a level and themes. The host selects the levels and their mix (as in the sets, easier, equal, harder); a field has at most 3 words of one theme (5 × 5).
- **Without 18+:** a word can have the mark 18+; a setting of the room (off by default) takes these words out of all sets. The own words stay.
- **Word database (optional):** the word sets can come from PostgreSQL; the game reads them again after each change, and continues with the last sets if the database stops.
- **Host of the room:** settings, start, pause, shuffle of the teams, removal of players.
- Only captains receive the colours of closed cards from the server. After a lost connection a player returns to the same place.

## Start

    docker build -t codenames-teams . && docker run --rm -p 8080:8080 codenames-teams

| Variable | Meaning |
|---|---|
| `DATA_DIRS` | directories with more card sets, separated by commas (in the image: `/data`) |
| `HOME_URL` | optional address of the link "all games" |
| `WORDS_DB` | optional PostgreSQL address with the word sets, `postgres://user@host/name`; they replace the word sets of the files |
| `WORDS_DB_PASSWORD_FILE` | file with the password for it |
| `BEHIND_PROXY` | `1` = all connections come through a proxy that adds the client to `X-Forwarded-For`; the limit of 60 connections for one address uses it. Without a proxy do not set it: a client can invent the header |

There is no login: protect a public server with a reverse proxy. The proxy must pass WebSocket connections and the `Host` header.
Games are only in the memory: a restart ends them.

## Card sets

    words/<id>.txt          "# name: …", "# lang: uk", "# order: 10", "# adult: yes" (optional), then one word per line;
                            after a word can be a tab and its level (easy, normal, hard), then a tab and its themes ("a; b"),
                            then a tab and the mark 18+
    pictures/<id>/set.txt   the same header; each .webp, .png or .jpg file of the directory is a card (square, about 512 px)

An id contains `a-z`, `0-9` and `-`. A set in `/data` replaces a built-in set with the same id. The program does not start with an incorrect set.
Sources and licences of the built-in sets: [data/SOURCES.md](data/SOURCES.md).

### Word database

The game only reads. It needs these tables (more columns are allowed; a minimal example is in `words_test.go`):
`words` (id, text, level 1–3 or null, state), `sets` (id, lang, name, adult, position, state), `set_words` (set_id, word_id),
`tags` (id, kind_id), `tag_kinds` (id, limit_on_field), `word_tags` (word_id, tag_id), `similar_words` (group_id, word_id).
Only rows with the state `active` are used. After a change send `NOTIFY words`. Tags of a kind with `limit_on_field` are the themes;
two words of one group in `similar_words` do not come on the same field.

## Development

The page is in `web/`: React, TypeScript and Material UI, built with Vite. `web/src/ui` is a copy of the common look of several programs:
do not change it here (`python3 web/src/ui/sync.py --check web/src/ui` in the CI finds a change). `web/src/game.css` has only the field, the teams and the turn.
The Go program contains the result, `web/dist`: build the page first. The Go tests do not need it.

    cd web && npm ci --ignore-scripts && npm run build
    go run .                                    # http://127.0.0.1:8080
    go test ./...                               # rules, rooms, server; with TEST_WORDS_DB=postgres://… (an empty database) also the word database
    cd e2e && npm ci && npx playwright install chromium && BASE=http://127.0.0.1:8080 npm test   # a game in five browsers

Every push is tested. Images of `main` are stored as `ghcr.io/regis13/codenames-teams:<commit>`.

Codenames is a board game by Vlaada Chvátil, published by Czech Games Edition. This project is not connected with them.
Code: MIT.
