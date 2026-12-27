// Command queries compares prebuilt SQLite reads and query construction separately.
package main

import (
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/doug-martin/goqu/v9"
	_ "github.com/doug-martin/goqu/v9/dialect/sqlite3"
	_ "modernc.org/sqlite"
)

type statement struct {
	sql  string
	args []any
}
type workload struct{ name, term, source string }

func (w workload) build(builder bool) statement {
	if !builder {
		switch w.name {
		case "list":
			return statement{w.source, nil}
		case "admin":
			return statement{w.source, []any{"", w.term, 0}}
		default:
			return statement{w.source, []any{w.term}}
		}
	}
	d := goqu.Dialect("sqlite3")
	if w.name == "admin" {
		// Keep the production CTEs and rebuild only the matching subquery.
		sub, args, err := d.From("drafts").Where(
			goqu.L("(? = '' OR state = ?)", "", ""),
			goqu.L("instr(lower(title), lower(?)) > 0", w.term),
		).Prepared(true).ToSQL()
		check(err)
		return statement{splice(w.source, sub), append(args, 0)}
	}
	q := d.From(goqu.T("articles").As("a")).Select("a.slug", "r.title", "a.published_at").
		Join(goqu.T("article_revisions").As("r"), goqu.On(goqu.I("r.id").Eq(goqu.I("a.published_revision_id")))).
		Where(goqu.I("a.published_revision_id").IsNotNull()).
		Order(goqu.I("a.published_at").Desc(), goqu.I("a.slug").Asc())
	if w.name == "public" {
		q = q.Where(goqu.L("(instr(lower(r.title), lower(?)) > 0 OR instr(lower(r.body), lower(?)) > 0)", w.term, w.term)).Limit(50)
	}
	text, args, err := q.Prepared(true).ToSQL()
	check(err)
	return statement{text, args}
}

func splice(source, sub string) string {
	left, rest, ok := strings.Cut(source, "SELECT * FROM drafts")
	if !ok {
		panic("missing matches CTE")
	}
	_, right, ok := strings.Cut(rest, "), page AS")
	if !ok {
		panic("missing page CTE")
	}
	return left + sub + "), page AS" + strings.Replace(right, "?3", "?", 1)
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func read(path string) string {
	b, err := os.ReadFile(path)
	check(err)
	return string(b)
}

func p95(times []int64) int64 {
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	return times[(len(times)*95-1)/100]
}

var sink statement

func compare(db *sql.DB, w workload, reps int) {
	pair := [2]statement{w.build(false), w.build(true)}
	var times [2][]int64
	for i, s := range pair {
		fmt.Fprintf(os.Stderr, "%s %d %s %v\n", w.name, i, s.sql, s.args)
	}
	verify(db, pair)
	for j := 0; j < reps; j++ {
		for k := 0; k < 2; k++ {
			i := (j + k) % 2
			start := time.Now()
			n := run(db, pair[i])
			times[i] = append(times[i], time.Since(start).Nanoseconds())
			if n == 0 && w.term == "common" {
				panic("missing hits")
			}
		}
	}
	for i, label := range []string{"sql", "goqu"} {
		allocations := testing.AllocsPerRun(500, func() { sink = w.build(i == 1) })
		builds := make([]int64, 1000)
		for j := range builds {
			start := time.Now()
			sink = w.build(i == 1)
			builds[j] = time.Since(start).Nanoseconds()
		}
		fmt.Printf("%s,%s,%s,%d,%.0f,%d\n", w.name, w.term, label, p95(builds), allocations, p95(times[i]))
	}
}

func main() {
	reps, err := strconv.Atoi(os.Args[1])
	check(err)
	db, err := sql.Open("sqlite", "file:fixture.db?mode=ro&_pragma=busy_timeout(5000)")
	check(err)
	defer db.Close()
	db.SetMaxOpenConns(2)
	compare(db, workload{"list", "", read("list.sql")}, reps)
	for _, name := range []string{"admin", "public"} {
		source := read(name + ".sql")
		for _, term := range []string{"common", "absent"} {
			compare(db, workload{name, term, source}, reps)
		}
		w := workload{name, "x' OR 1=1 --%_", source}
		prepared := w.build(true)
		if strings.Contains(prepared.sql, w.term) {
			panic("term must be bound")
		}
		verify(db, [2]statement{w.build(false), prepared})
	}
}

func query(db *sql.DB, s statement) *sql.Rows {
	rows, err := db.Query(s.sql, s.args...)
	check(err)
	return rows
}

func run(db *sql.DB, s statement) int {
	rows := query(db, s)
	defer rows.Close()
	n := 0
	for rows.Next() {
		n++
	}
	check(rows.Err())
	return n
}

// Use two cursors to check every ordered cell without retaining a million rows.
func verify(db *sql.DB, pair [2]statement) {
	a := query(db, pair[0])
	defer a.Close()
	b := query(db, pair[1])
	defer b.Close()
	cols, err := a.Columns()
	check(err)
	var left, right []any
	for range cols {
		left = append(left, new(any))
		right = append(right, new(any))
	}
	for a.Next() {
		if !b.Next() {
			panic("builder returned fewer rows")
		}
		check(a.Scan(left...))
		check(b.Scan(right...))
		if !reflect.DeepEqual(left, right) {
			panic("different row")
		}
	}
	if b.Next() {
		panic("builder returned extra rows")
	}
	check(a.Err())
	check(b.Err())
}
