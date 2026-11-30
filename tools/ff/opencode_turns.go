package main

import (
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

type openCodeTurnCount struct {
	prompts int
	replies int
}

// fillOpenCodeTurns counts questions and answers for Rune sessions. Magpie's
// listing never increments those for OpenCode, and the reply text lives in
// session_part rather than the message row.
func fillOpenCodeTurns(rows []sessionRow) {
	byDB := map[string][]int{}
	for i := range rows {
		if rows[i].Agent != "opencode" || rows[i].Prompts != 0 || rows[i].Replies != 0 {
			continue
		}
		db, _, ok := strings.Cut(rows[i].Path, "#")
		if !ok || !strings.EqualFold(filepath.Ext(db), ".db") {
			continue
		}
		byDB[db] = append(byDB[db], i)
	}
	for db, indexes := range byDB {
		counts, err := openCodeTurnCounts(db)
		if err != nil {
			continue
		}
		for _, i := range indexes {
			count := counts[rows[i].ID]
			rows[i].Prompts = count.prompts
			rows[i].Replies = count.replies
			if rows[i].Messages == 0 {
				rows[i].Messages = count.prompts + count.replies
			}
		}
	}
}

func openCodeTurnCounts(path string) (map[string]openCodeTurnCount, error) {
	db, err := provider.OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`
		SELECT session_id,
			SUM(type = 'user'),
			SUM(type = 'assistant' AND id IN (
				SELECT message_id FROM session_part
				WHERE type = 'text' AND length(trim(COALESCE(json_extract(data, '$.text'), ''))) > 0
			))
		FROM session_message
		WHERE type IN ('user', 'assistant')
		GROUP BY session_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]openCodeTurnCount{}
	for rows.Next() {
		var id string
		var prompts, replies int
		if err := rows.Scan(&id, &prompts, &replies); err != nil {
			return nil, err
		}
		out[id] = openCodeTurnCount{prompts, replies}
	}
	return out, rows.Err()
}
