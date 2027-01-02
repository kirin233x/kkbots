// Package store 把数据存进 SQLite。对象按类别存成 JSON，消息和日志单独建表。
package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kirin233x/kkbots/internal/model"

	_ "modernc.org/sqlite" // 不依赖 cgo 的驱动
)

// Store 是一个打开的数据库。
type Store struct{ db *sql.DB }

// Tx 是一个事务里能做的操作。
type Tx struct{ tx *sql.Tx }

const schema = `
CREATE TABLE IF NOT EXISTS obj (kind TEXT, id TEXT, data TEXT NOT NULL, PRIMARY KEY (kind, id));
CREATE TABLE IF NOT EXISTS message (seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT UNIQUE, chat TEXT, data TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS message_chat ON message (chat, seq);
CREATE TABLE IF NOT EXISTS log (n INTEGER PRIMARY KEY AUTOINCREMENT, run TEXT, line TEXT);
CREATE INDEX IF NOT EXISTS log_run ON log (run, n);
`

// Open 打开或新建数据库。
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	// 只用一个连接：写操作天然串行，事务里不能再从外面读写。
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("建表: %w", err)
	}
	return &Store{db: db}, nil
}

// Close 关闭数据库。
func (s *Store) Close() error { return s.db.Close() }

// Update 在一个事务里执行 fn，出错则全部撤销。
func (s *Store) Update(fn func(*Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(&Tx{tx}); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Put 写入一个对象。
func (t *Tx) Put(kind, id string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(`INSERT INTO obj (kind, id, data) VALUES (?, ?, ?)
		ON CONFLICT (kind, id) DO UPDATE SET data = excluded.data`, kind, id, string(b))
	return err
}

// Delete 删除一个对象。
func (t *Tx) Delete(kind, id string) error {
	_, err := t.tx.Exec(`DELETE FROM obj WHERE kind = ? AND id = ?`, kind, id)
	return err
}

// AddMessage 追加消息并填上序号。
func (t *Tx) AddMessage(m *model.Message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	r, err := t.tx.Exec(`INSERT INTO message (id, chat, data) VALUES (?, ?, ?)`, m.ID, m.ChatID, string(b))
	if err != nil {
		return err
	}
	m.Seq, err = r.LastInsertId()
	return err
}

// PutMessage 改写已有的消息。
func (t *Tx) PutMessage(m *model.Message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(`UPDATE message SET data = ? WHERE id = ?`, string(b), m.ID)
	return err
}

// DeleteChatMessages 删掉一个会话的全部消息。
func (t *Tx) DeleteChatMessages(chat string) error {
	_, err := t.tx.Exec(`DELETE FROM message WHERE chat = ?`, chat)
	return err
}

// Load 逐个读出某类对象。
func Load[T any](s *Store, kind string, each func(T)) error {
	rows, err := s.db.Query(`SELECT data FROM obj WHERE kind = ?`, kind)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		var v T
		if err := json.Unmarshal([]byte(data), &v); err != nil {
			return fmt.Errorf("读 %s: %w", kind, err)
		}
		each(v)
	}
	return rows.Err()
}

func (s *Store) messages(query string, args ...any) ([]model.Message, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Message{}
	for rows.Next() {
		var seq int64
		var data string
		if err := rows.Scan(&seq, &data); err != nil {
			return nil, err
		}
		var m model.Message
		if err := json.Unmarshal([]byte(data), &m); err != nil {
			return nil, err
		}
		m.Seq = seq
		out = append(out, m)
	}
	return out, rows.Err()
}

// Before 返回 before 之前最近的 limit 条，按时间正序。before 为 0 表示最新。
func (s *Store) Before(chat string, before int64, limit int) ([]model.Message, error) {
	if before <= 0 {
		before = 1<<63 - 1
	}
	return s.messages(`SELECT seq, data FROM (SELECT seq, data FROM message WHERE chat = ? AND seq < ? ORDER BY seq DESC LIMIT ?) ORDER BY seq`, chat, before, limit)
}

// After 返回 after 之后的消息，最多 limit 条最近的。
func (s *Store) After(chat string, after int64, limit int) ([]model.Message, error) {
	return s.messages(`SELECT seq, data FROM (SELECT seq, data FROM message WHERE chat = ? AND seq > ? ORDER BY seq DESC LIMIT ?) ORDER BY seq`, chat, after, limit)
}

// Search 找正文或卡片里同时含有这些词的消息，新的在前。应用自己发的提示不算。
func (s *Store) Search(words []string, limit int) ([]model.Message, error) {
	const body = `(json_extract(data, '$.text') || ' ' || coalesce(json_extract(data, '$.card.title'), '') || ' ' || coalesce(json_extract(data, '$.card.detail'), ''))`
	query := `SELECT seq, data FROM message WHERE json_extract(data, '$.kind') <> 'notice'`
	var args []any
	for _, w := range words {
		query += ` AND ` + body + ` LIKE ? ESCAPE '\'`
		args = append(args, "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(w)+"%")
	}
	return s.messages(query+` ORDER BY seq DESC LIMIT ?`, append(args, limit)...)
}

// Files 找带文件的消息，新的在前。chat、sender 空着表示不限。
func (s *Store) Files(chat, sender string, limit int) ([]model.Message, error) {
	query, args := `SELECT seq, data FROM message WHERE json_array_length(data, '$.files') > 0`, []any{}
	if chat != "" {
		query, args = query+` AND chat = ?`, append(args, chat)
	}
	if sender != "" {
		query, args = query+` AND json_extract(data, '$.sender') = ?`, append(args, sender)
	}
	return s.messages(query+` ORDER BY seq DESC LIMIT ?`, append(args, limit)...)
}

// Live 找还没写完的消息，上次中途退出时会留下。
func (s *Store) Live() ([]model.Message, error) {
	return s.messages(`SELECT seq, data FROM message WHERE json_extract(data, '$.live') = 1`)
}

// Message 按 id 取一条。
func (s *Store) Message(id string) (model.Message, error) {
	ms, err := s.messages(`SELECT seq, data FROM message WHERE id = ?`, id)
	if err != nil {
		return model.Message{}, err
	}
	if len(ms) == 0 {
		return model.Message{}, sql.ErrNoRows
	}
	return ms[0], nil
}

// AddLog 记一行运行日志。
func (s *Store) AddLog(run, line string) error {
	_, err := s.db.Exec(`INSERT INTO log (run, line) VALUES (?, ?)`, run, line)
	return err
}

// Logs 返回一次运行的日志（点开才读）。
func (s *Store) Logs(run string) ([]string, error) {
	rows, err := s.db.Query(`SELECT line FROM (SELECT n, line FROM log WHERE run = ? ORDER BY n DESC LIMIT 2000) ORDER BY n`, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
