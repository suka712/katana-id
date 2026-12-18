package audit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ClickHouse talks to a ClickHouse server over its HTTP interface, which
// needs no driver: inserts go as RowBinary.
type ClickHouse struct {
	endpoint string // scheme://host:port/
	user     string
	password string
	database string
	hc       *http.Client
}

// OpenClickHouse takes http(s)://user:password@host:8123/database. It
// doesn't connect; Ping does.
func OpenClickHouse(dsn string) (*ClickHouse, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return nil, errors.New("audit: ClickHouse address must be http(s)://user:password@host:8123/database")
	}
	c := &ClickHouse{
		endpoint: u.Scheme + "://" + u.Host + "/",
		database: strings.Trim(u.Path, "/"),
		hc:       &http.Client{Timeout: 2 * time.Minute},
	}
	if c.database == "" {
		c.database = "default"
	}
	if u.User != nil {
		c.user = u.User.Username()
		c.password, _ = u.User.Password()
	}
	return c, nil
}

// Database is the database the DSN named.
func (c *ClickHouse) Database() string { return c.database }

func (c *ClickHouse) do(ctx context.Context, params url.Values, body io.Reader) ([]byte, error) {
	params.Set("database", c.database)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+"?"+params.Encode(), body)
	if err != nil {
		return nil, err
	}
	if c.user != "" {
		req.Header.Set("X-ClickHouse-User", c.user)
		req.Header.Set("X-ClickHouse-Key", c.password)
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	out, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 400 {
			msg = msg[:400] + "..."
		}
		return nil, fmt.Errorf("clickhouse: %s: %s", res.Status, msg)
	}
	return out, nil
}

// Exec runs a statement.
func (c *ClickHouse) Exec(ctx context.Context, sql string) error {
	_, err := c.do(ctx, url.Values{}, strings.NewReader(sql))
	return err
}

// Query runs a query and returns its result as tab-separated text.
func (c *ClickHouse) Query(ctx context.Context, sql string) (string, error) {
	out, err := c.do(ctx, url.Values{"default_format": {"TabSeparated"}}, strings.NewReader(sql))
	return strings.TrimSpace(string(out)), err
}

// Ping checks the server answers and the credentials work.
func (c *ClickHouse) Ping(ctx context.Context) error {
	_, err := c.Query(ctx, "SELECT 1")
	return err
}

// insert sends rows encoded as RowBinary. ClickHouse drops an insert whose
// token it has already seen (within the table's deduplication window), so
// retrying with the same token is safe.
func (c *ClickHouse) insert(ctx context.Context, sql, token string, rows []byte) error {
	_, err := c.do(ctx, url.Values{"query": {sql}, "insert_deduplication_token": {token}}, bytes.NewReader(rows))
	return err
}

// Table is the audit table. ORDER BY user and time: the console's question is
// "what have agents done for this user lately?". stream_id and stream_seq say
// which batch of which stream a row came from, which is how an ingester
// finds where it left off. Rows older than the TTL are dropped, even on
// insert. ZSTD(1) costs no more CPU than LZ4 here, to insert or to merge,
// and stores 27% less (measured Dec 2026).
const Table = "audit_events"

const createTable = `CREATE TABLE IF NOT EXISTS ` + Table + ` (
	time        DateTime64(6, 'UTC') CODEC(Delta, ZSTD(1)),
	kind        Enum8('issue' = 1, 'verify' = 2, 'decide' = 3, 'revoke' = 4),
	outcome     LowCardinality(String),
	user_id     String,
	agent_id    LowCardinality(String),
	audience    LowCardinality(String),
	action      LowCardinality(String),
	rule        LowCardinality(String),
	task        String CODEC(ZSTD(1)),
	token_id    String CODEC(ZSTD(1)),
	node        LowCardinality(String),
	seq         UInt64 CODEC(Delta, ZSTD(1)),
	stream_id   UInt64 CODEC(ZSTD(1)),
	stream_seq  UInt64 CODEC(Delta, ZSTD(1)),
	ingested    DateTime64(6, 'UTC') DEFAULT now64(6) CODEC(Delta, ZSTD(1)),
	INDEX stream_seq_range stream_seq TYPE minmax GRANULARITY 1
) ENGINE = MergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (user_id, time)
TTL toDateTime(time) + INTERVAL 90 DAY
SETTINGS non_replicated_deduplication_window = 1000`

const insertRows = `INSERT INTO ` + Table + ` (time, kind, outcome, user_id, agent_id, audience, action, rule, task, token_id, node, seq, stream_id, stream_seq) FORMAT RowBinary`

// Migrate creates the audit table if it doesn't exist.
func (c *ClickHouse) Migrate(ctx context.Context) error {
	return c.Exec(ctx, createTable)
}
