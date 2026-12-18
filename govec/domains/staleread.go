package domains

// The stale read vectors of block D05.4 (pkg/sessiontxn/staleread, tidb-rs D05.4 stale read
// spec §5.3).
//
// Domain "staleread_asof", op `as_of_ts`: staleread.CalculateAsOfTsExpr of an AS OF
// expression. tidb-rs evaluates the expression with the planner over the session's
// expression context, so the replay is in the session crate (crates/session, rank 15),
// above tidb-sessiontxn whose replays (sessiontxn domain) use a mock session without a
// planner. Args: [cfg, expr]; cfg = {tz, now, stale_ts, min_safe_ts}: the session time
// zone, the `timestamp` variable, the oracle's GetStaleTimestamp (0: the statement time
// falls back to `timestamp`) and the store's GetMinSafeTS (TIDB_BOUNDED_STALENESS). A
// fresh mock.Context per record. Out: [ts, null] or [null, error text].
//
// Ops of the "sessiontxn" domain (domains/sessiontxn.go):
//
// `read_staleness_ts`: staleread.CalculateTsWithReadStaleness. Args: [cfg, staleness]
// with cfg = {now, min_safe_ts, current_ts} (current_ts: the oracle's ValidateReadTS fails
// with ErrFutureTSRead above it) and staleness a time.Duration (ns, negative). Out:
// [ts, null] or [null, error text].
//
// `processor`: one staleReadProcessor (NewStaleReadProcessor) over a session state, driven
// by the preprocessor's calls of one statement: OnSelectTable per table name (with or
// without AS OF) or one OnExecutePreparedStmt (with or without a prepared evaluator).
// Args: [cfg, events]; cfg = {in_txn, txn_stale, txn_start_ts, tx_read_ts,
// read_staleness (s), external, external_ts, external_err, now, min_safe_ts, current_ts};
// an event = {kind: "table" | "execute", as_of: AS OF expression or "", evaluator: "" |
// "as_of" | "staleness" | "ts", staleness (s), ts}. The domain is a mock domain (its
// InfoSchema at any ts > 0). Out: per event [IsStaleness, GetStalenessReadTS, has evaluator,
// has InfoSchema, error text or null], then the prepare evaluator's result at the end
// ([ts, null], [null, error text]) or null without one.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/domain"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/sessionctx"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/sessiontxn/staleread"
	"github.com/pingcap/tidb/pkg/store/mockstore"
	"github.com/pingcap/tidb/pkg/util/mock"
	"github.com/tikv/client-go/v2/oracle"
)

const stalereadAsofSeed = 20261218

const stalereadUtil = "pkg/sessiontxn/staleread/util.go"

func init() {
	vec.Register(&vec.Domain{
		Name:     "staleread_asof",
		Seed:     stalereadAsofSeed,
		Coverage: map[string]vec.Coverage{"as_of_ts": {Min: 300, GoFuncs: []string{stalereadUtil + ":CalculateAsOfTsExpr"}}},
		Files:    []string{stalereadUtil},
		Exempt:   stalereadAsofExempt(),
		Gzip:     true,
		Generate: stalereadAsofGenerate,
		Exec:     stalereadAsofExec,
	})
}

// stalereadAsofExempt: the rest of util.go is covered or exempt by the sessiontxn domain.
func stalereadAsofExempt() map[string]string {
	other := "covered or exempt by the sessiontxn domain (this domain covers CalculateAsOfTsExpr only)"
	return map[string]string{
		stalereadUtil + ":CalculateTsWithReadStaleness": other,
		stalereadUtil + ":GetExternalTimestamp":         other,
		stalereadUtil + ":IsStmtStaleness":              other,
	}
}

// staleOracle: a fixed GetStaleTimestamp and a ValidateReadTS that fails above currentTS
// (as PD's: ErrFutureTSRead; 0: no limit).
type staleOracle struct {
	oracle.Oracle
	staleTS, currentTS uint64
}

func (o *staleOracle) GetStaleTimestamp(context.Context, string, uint64) (uint64, error) {
	return o.staleTS, nil
}

func (o *staleOracle) ValidateReadTS(_ context.Context, readTS uint64, _ bool, _ *oracle.Option) error {
	if o.currentTS != 0 && readTS > o.currentTS {
		return oracle.ErrFutureTSRead{ReadTS: readTS, CurrentTS: o.currentTS}
	}
	return nil
}

// staleStore: the mockstore with the staleOracle and a fixed GetMinSafeTS.
type staleStore struct {
	kv.Storage
	o         *staleOracle
	minSafeTS uint64
}

func (s *staleStore) GetOracle() oracle.Oracle   { return s.o }
func (s *staleStore) GetMinSafeTS(string) uint64 { return s.minSafeTS }

type staleCfg struct {
	TZ        string `json:"tz,omitempty"`
	Now       string `json:"now"`
	StaleTS   uint64 `json:"stale_ts,omitempty"`
	MinSafeTS uint64 `json:"min_safe_ts"`
	CurrentTS uint64 `json:"current_ts,omitempty"`
}

// staleSession: a fresh mock.Context over a staleStore, in the time zone, with the
// `timestamp` variable.
func staleSession(cfg staleCfg) (*mock.Context, error) {
	if sessiontxnStore == nil {
		st, err := mockstore.NewMockStore()
		if err != nil {
			return nil, err
		}
		sessiontxnStore = st
	}
	sctx := mock.NewContext()
	sctx.Store = &staleStore{
		Storage:   sessiontxnStore,
		o:         &staleOracle{Oracle: sessiontxnStore.GetOracle(), staleTS: cfg.StaleTS, currentTS: cfg.CurrentTS},
		minSafeTS: cfg.MinSafeTS,
	}
	vars := sctx.GetSessionVars()
	if cfg.TZ != "" {
		if err := vars.SetSystemVar("time_zone", cfg.TZ); err != nil {
			return nil, err
		}
		vars.StmtCtx.SetTimeZone(vars.Location())
	}
	if err := vars.SetSystemVar("timestamp", cfg.Now); err != nil {
		return nil, err
	}
	return sctx, nil
}

func staleResult(ts uint64, err error) []any {
	if err != nil {
		return []any{nil, err.Error()}
	}
	return []any{ts, nil}
}

// staleAsOf parses "SELECT * FROM t AS OF TIMESTAMP <expr>" and returns its table name.
func staleAsOf(expr string) (*ast.TableName, error) {
	sql := "SELECT * FROM t"
	if expr != "" {
		sql += " AS OF TIMESTAMP " + expr
	}
	stmt, err := parser.New().ParseOneStmt(sql, "", "")
	if err != nil {
		return nil, err
	}
	return stmt.(*ast.SelectStmt).From.TableRefs.Left.(*ast.TableSource).Source.(*ast.TableName), nil
}

func stalereadAsofExec(op string, args []json.RawMessage) (any, error) {
	if op != "as_of_ts" {
		return nil, fmt.Errorf("unknown op %q", op)
	}
	sctx, err := staleSession(arg[staleCfg](args, 0))
	if err != nil {
		return nil, err
	}
	tn, err := staleAsOf(arg[string](args, 1))
	if err != nil {
		return nil, err
	}
	return staleResult(staleread.CalculateAsOfTsExpr(context.Background(), sctx.GetPlanCtx(), tn.AsOf.TsExpr)), nil
}

// staleNowMs: a statement time (ms) in 2001-2033.
func staleNowMs(rng *rand.Rand) int64 {
	return 1_000_000_000_000 + rng.Int64N(1_000_000_000_000)
}

// staleNow: the `timestamp` variable for nowMs, with 0-6 fractional digits.
func staleNow(rng *rand.Rand, nowMs int64) string {
	s := fmt.Sprintf("%d", nowMs/1000)
	switch rng.IntN(4) {
	case 0:
		return s
	case 1:
		return fmt.Sprintf("%s.%03d", s, nowMs%1000)
	case 2:
		return fmt.Sprintf("%s.%03d%03d", s, nowMs%1000, rng.IntN(1000))
	}
	return fmt.Sprintf("%s.%d", s, nowMs%10)
}

func staleTSAt(ms int64) uint64 { return oracle.GoTimeToTS(time.UnixMilli(ms)) }

func staleDatetime(rng *rand.Rand) string {
	t := time.UnixMilli(staleNowMs(rng)).UTC()
	s := t.Format("2006-01-02 15:04:05")
	switch rng.IntN(4) {
	case 0:
		s += fmt.Sprintf(".%03d", rng.IntN(1000))
	case 1:
		s += fmt.Sprintf(".%06d", rng.IntN(1_000_000))
	case 2:
		s += fmt.Sprintf(".%d", rng.IntN(10))
	}
	return s
}

var staleTZs = []string{"UTC", "+00:00", "+08:00", "-05:30", "+14:00", "Asia/Tokyo", "America/New_York", "Europe/Berlin"}

func staleAsOfExpr(rng *rand.Rand) string {
	n := 1 + rng.IntN(600)
	switch rng.IntN(16) {
	case 0:
		return "NULL"
	case 1:
		return "now()"
	case 2:
		return fmt.Sprintf("now() - interval %d second", n)
	case 3:
		return fmt.Sprintf("now(3) - interval %d microsecond", n*1000+rng.IntN(1000))
	case 4:
		return fmt.Sprintf("date_sub(now(), interval %d minute)", n)
	case 5:
		return fmt.Sprintf("tidb_bounded_staleness(now() - interval %d second, now())", n)
	case 6:
		return fmt.Sprintf("tidb_bounded_staleness('%s', '%s')", staleDatetime(rng), staleDatetime(rng))
	case 7:
		return fmt.Sprintf("'%s%s'", staleDatetime(rng), []string{"+08:00", "-03:30", "Z", "+00:00"}[rng.IntN(4)])
	case 8:
		t := time.UnixMilli(staleNowMs(rng)).UTC()
		if rng.IntN(2) == 0 {
			return t.Format("20060102150405")
		}
		return t.Format("20060102150405") + fmt.Sprintf(".%d", rng.IntN(1000))
	case 9:
		return []string{"'abc'", "'2021-02-30 00:00:00'", "'1969-12-31 23:59:59'", "'2038-01-19 03:14:08'", "'1970-01-01 00:00:01'", "''", "0", "'2021-04-27'"}[rng.IntN(8)]
	case 10:
		return fmt.Sprintf("date_add('%s', interval %d microsecond)", staleDatetime(rng), rng.IntN(2_000_000))
	case 11:
		return fmt.Sprintf("cast('%s' as datetime(6))", staleDatetime(rng))
	case 12:
		return fmt.Sprintf("tidb_parse_tso(%d)", staleTSAt(staleNowMs(rng))+uint64(rng.IntN(1<<18)))
	}
	return fmt.Sprintf("'%s'", staleDatetime(rng))
}

func stalereadAsofGenerate(g *vec.Gen, rng *rand.Rand) {
	for _, e := range []string{"NULL", "'2021-04-27 12:00:00.123456'", "'2021-04-27 12:00:00+08:00'", "now()", "'abc'"} {
		for _, tz := range []string{"UTC", "+08:00"} {
			g.Add("sys/as_of_ts", "as_of_ts", staleCfg{TZ: tz, Now: "1619524800.5", StaleTS: staleTSAt(1_619_524_800_123)}, e)
		}
	}
	for i := 0; i < 360; i++ {
		nowMs := staleNowMs(rng)
		cfg := staleCfg{TZ: staleTZs[rng.IntN(len(staleTZs))], Now: staleNow(rng, nowMs)}
		if rng.IntN(4) > 0 {
			cfg.StaleTS = staleTSAt(nowMs - rng.Int64N(5000))
		}
		if rng.IntN(3) > 0 {
			cfg.MinSafeTS = staleTSAt(nowMs - rng.Int64N(1_200_000))
		}
		g.Add(fmt.Sprintf("rand/as_of_ts/%d", i), "as_of_ts", cfg, staleAsOfExpr(rng))
	}
}

// staleProcCfg: the session state of a `processor` record.
type staleProcCfg struct {
	InTxn         bool   `json:"in_txn"`
	TxnStale      bool   `json:"txn_stale"`
	TxnStartTS    uint64 `json:"txn_start_ts"`
	TxReadTS      uint64 `json:"tx_read_ts"`
	ReadStaleness int64  `json:"read_staleness"`
	External      bool   `json:"external"`
	ExternalTS    uint64 `json:"external_ts"`
	ExternalErr   string `json:"external_err"`
	Now           string `json:"now"`
	MinSafeTS     uint64 `json:"min_safe_ts"`
	CurrentTS     uint64 `json:"current_ts"`
}

type staleEvent struct {
	Kind      string `json:"kind"`
	AsOf      string `json:"as_of"`
	Evaluator string `json:"evaluator"`
	Staleness int64  `json:"staleness"`
	TS        uint64 `json:"ts"`
}

func sessiontxnReadStalenessTS(cfg staleCfg, staleness int64) (any, error) {
	sctx, err := staleSession(cfg)
	if err != nil {
		return nil, err
	}
	return staleResult(staleread.CalculateTsWithReadStaleness(context.Background(), sctx, time.Duration(staleness))), nil
}

func sessiontxnProcessor(cfg staleProcCfg, events []staleEvent) (any, error) {
	sctx, err := staleSession(staleCfg{Now: cfg.Now, MinSafeTS: cfg.MinSafeTS, CurrentTS: cfg.CurrentTS})
	if err != nil {
		return nil, err
	}
	// A mock domain whose InfoSchema is known from ts 1 (its snapshot InfoSchema at any
	// later ts).
	dom := domain.NewMockDomain()
	dom.InfoCache().Insert(dom.InfoSchema(), 1)
	sctx.BindDomain(dom)
	vars := sctx.GetSessionVars()
	vars.SetInTxn(cfg.InTxn)
	if cfg.TxnStale {
		vars.TxnCtx.IsStaleness = true
		vars.TxnCtx.StartTS = cfg.TxnStartTS
		vars.TxnCtx.InfoSchema = dom.InfoSchema()
	}
	if cfg.TxReadTS != 0 {
		vars.TxnReadTS = variable.NewTxnReadTS(cfg.TxReadTS)
	}
	vars.ReadStaleness = time.Duration(cfg.ReadStaleness) * time.Second
	vars.EnableExternalTSRead = cfg.External
	prevExternal := variable.GetExternalTimestamp
	defer func() { variable.GetExternalTimestamp = prevExternal }()
	variable.GetExternalTimestamp = func(context.Context) (uint64, error) {
		if cfg.ExternalErr != "" {
			return 0, errors.New(cfg.ExternalErr)
		}
		return cfg.ExternalTS, nil
	}

	ctx := context.Background()
	p := staleread.NewStaleReadProcessor(ctx, sctx)
	var out []any
	var asOfs []*ast.TableName
	for _, ev := range events {
		var err error
		switch ev.Kind {
		case "table":
			tn, perr := staleAsOf(ev.AsOf)
			if perr != nil {
				return nil, perr
			}
			asOfs = append(asOfs, tn)
			err = p.OnSelectTable(tn)
		default:
			var evaluator staleread.StalenessTSEvaluator
			switch ev.Evaluator {
			case "as_of":
				tn, perr := staleAsOf(ev.AsOf)
				if perr != nil {
					return nil, perr
				}
				// parseAndValidateAsOf, the closure of staleReadProcessor.OnSelectTable.
				evaluator = func(ctx context.Context, sctx sessionctx.Context) (uint64, error) {
					ts, err := staleread.CalculateAsOfTsExpr(ctx, sctx.GetPlanCtx(), tn.AsOf.TsExpr)
					if err != nil {
						return 0, err
					}
					return ts, sessionctx.ValidateSnapshotReadTS(ctx, sctx.GetStore(), ts, true)
				}
			case "staleness":
				d := time.Duration(ev.Staleness) * time.Second
				evaluator = func(ctx context.Context, sctx sessionctx.Context) (uint64, error) {
					return staleread.CalculateTsWithReadStaleness(ctx, sctx, d)
				}
			case "ts":
				ts := ev.TS
				evaluator = func(context.Context, sessionctx.Context) (uint64, error) { return ts, nil }
			}
			err = p.OnExecutePreparedStmt(evaluator)
		}
		var msg any
		if err != nil {
			msg = err.Error()
		}
		out = append(out, []any{p.IsStaleness(), p.GetStalenessReadTS(), p.GetStalenessTSEvaluatorForPrepare() != nil, p.GetStalenessInfoSchema() != nil, msg})
	}
	var final any
	if ev := p.GetStalenessTSEvaluatorForPrepare(); ev != nil {
		final = staleResult(ev(ctx, sctx))
	}
	return append(out, final), nil
}

// sessiontxnStaleGenerate generates the read_staleness_ts and processor records (after
// the older ops, so their records keep their random streams).
func sessiontxnStaleGenerate(g *vec.Gen, rng *rand.Rand) {
	for i := 0; i < 240; i++ {
		nowMs := staleNowMs(rng)
		staleness := -rng.Int64N(20_000) * int64(time.Millisecond)
		if rng.IntN(4) == 0 {
			staleness = -rng.Int64N(600) * int64(time.Second)
		}
		cfg := staleCfg{Now: staleNow(rng, nowMs), CurrentTS: staleTSAt(nowMs - 3000 + rng.Int64N(6000))}
		switch rng.IntN(5) {
		case 0: // no safe ts: the earliest time of the range
		case 1: // before the range
			cfg.MinSafeTS = staleTSAt(nowMs + staleness/int64(time.Millisecond) - 1 - rng.Int64N(10_000))
		case 2: // after now
			cfg.MinSafeTS = staleTSAt(nowMs + 1 + rng.Int64N(10_000))
		default: // inside the range
			cfg.MinSafeTS = staleTSAt(nowMs + staleness/int64(time.Millisecond) + rng.Int64N(1-staleness/int64(time.Millisecond)))
		}
		g.Add(fmt.Sprintf("rand/read_staleness_ts/%d", i), "read_staleness_ts", cfg, staleness)
	}
	for i := 0; i < 480; i++ {
		nowMs := staleNowMs(rng)
		ts := func() uint64 { return staleTSAt(nowMs - rng.Int64N(60_000)) }
		cfg := staleProcCfg{
			InTxn:     rng.IntN(4) == 0,
			Now:       staleNow(rng, nowMs),
			MinSafeTS: staleTSAt(nowMs - rng.Int64N(30_000)),
			CurrentTS: staleTSAt(nowMs - 2000 + rng.Int64N(4000)),
		}
		if cfg.InTxn && rng.IntN(2) == 0 {
			cfg.TxnStale, cfg.TxnStartTS = true, ts()
		}
		if rng.IntN(4) == 0 {
			cfg.TxReadTS = ts()
		}
		if rng.IntN(4) == 0 {
			cfg.ReadStaleness = -1 - rng.Int64N(20)
		}
		if rng.IntN(3) == 0 {
			cfg.External = true
			cfg.ExternalTS = []uint64{0, ts()}[rng.IntN(2)]
			if rng.IntN(5) == 0 {
				cfg.ExternalErr = "external timestamp unavailable"
			}
		}
		asOf := func() string {
			switch rng.IntN(6) {
			case 0:
				return "NULL"
			case 1: // maybe in the future
				return fmt.Sprintf("'%s'", time.UnixMilli(nowMs-1500+rng.Int64N(3000)).UTC().Format("2006-01-02 15:04:05.000"))
			}
			return fmt.Sprintf("'%s'", time.UnixMilli(nowMs-rng.Int64N(60_000)).UTC().Format("2006-01-02 15:04:05.000"))
		}
		var events []staleEvent
		if rng.IntN(3) == 0 {
			ev := staleEvent{Kind: "execute"}
			switch rng.IntN(4) {
			case 1:
				ev.Evaluator, ev.AsOf = "as_of", asOf()
			case 2:
				ev.Evaluator, ev.Staleness = "staleness", -1-rng.Int64N(20)
			case 3:
				ev.Evaluator, ev.TS = "ts", ts()
			}
			events = append(events, ev)
			if rng.IntN(5) == 0 {
				events = append(events, staleEvent{Kind: "execute"})
			}
		} else {
			first := ""
			for k := 0; k < 1+rng.IntN(4); k++ {
				ev := staleEvent{Kind: "table"}
				switch rng.IntN(4) {
				case 0: // the same AS OF as the first table
					ev.AsOf = first
				case 1:
					ev.AsOf = asOf()
				}
				if k == 0 {
					first = ev.AsOf
				}
				events = append(events, ev)
			}
		}
		g.Add(fmt.Sprintf("rand/processor/%d", i), "processor", cfg, events)
	}
}
