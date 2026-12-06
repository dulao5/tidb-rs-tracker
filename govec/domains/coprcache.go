package domains

// Domain "coprcache": pkg/store/copr/coprocessor_cache.go (block D07.4, the coprocessor
// cache under the cache exception A3; tidb-rs specs/exceptions/A3-copr-cache/spec.md).
//
// What tidb-rs keeps from Go is recorded: the cache key format, the two admission checks,
// the nil / error conditions of newCoprCache, and Get / Set of entries that fit the
// capacity. The cache structure itself (ristretto: TinyLFU admission, sampled LFU eviction,
// asynchronous Set) is replaced by A3, so no record fills the cache: every "getset" record
// stays far below the capacity, and Go's asynchronous Set is made visible with
// ristretto's Wait() after each Set.
//
// Values: bytes are hex. A config is {cap, ranges, result, ms}: CapacityMB,
// AdmissionMaxRanges, AdmissionMaxResultMB, AdmissionMinProcessMs.
//
// Records:
//   - "key": args [tp, data, ranges, pagingSize] -> coprCacheBuildKey of a
//     coprocessor.Request with those fields: the key, or the error.
//   - "new": args [config] -> newCoprCache: "nil", "cache", or the error.
//   - "reqadm": args [config, ranges] -> CheckRequestAdmission(ranges).
//   - "respadm": args [config, dataSize, processTimeNs, pagingTaskIdx] -> CheckResponseAdmission.
//   - "getset": args [config, steps]: ["set", key, data, ts, regionID, version, pageStart|null,
//     pageEnd|null] -> Set's result; ["get", key] -> null or {data, ts, region, ver, ps, pe}
//     (ps / pe null for a nil slice).

import (
	"encoding/json"
	"math/rand/v2"
	"time"
	"unsafe"

	"github.com/dgraph-io/ristretto"
	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/kvproto/pkg/coprocessor"
	"github.com/tikv/client-go/v2/config"
)

const coprCacheSeed = 20261206

//go:linkname coprCacheBuildKey github.com/pingcap/tidb/pkg/store/copr.coprCacheBuildKey
func coprCacheBuildKey(copReq *coprocessor.Request) ([]byte, error)

//go:linkname coprNewCoprCache github.com/pingcap/tidb/pkg/store/copr.newCoprCache
func coprNewCoprCache(config *config.CoprocessorCache) (unsafe.Pointer, error)

//go:linkname coprCacheCheckRequestAdmission github.com/pingcap/tidb/pkg/store/copr.(*coprCache).CheckRequestAdmission
func coprCacheCheckRequestAdmission(c unsafe.Pointer, ranges int) bool

//go:linkname coprCacheCheckResponseAdmission github.com/pingcap/tidb/pkg/store/copr.(*coprCache).CheckResponseAdmission
func coprCacheCheckResponseAdmission(c unsafe.Pointer, dataSize int, processTime time.Duration, pagingTaskIdx uint32) bool

//go:linkname coprCacheGet github.com/pingcap/tidb/pkg/store/copr.(*coprCache).Get
func coprCacheGet(c unsafe.Pointer, key []byte) *coprCacheValueMirror

//go:linkname coprCacheSet github.com/pingcap/tidb/pkg/store/copr.(*coprCache).Set
func coprCacheSet(c unsafe.Pointer, key []byte, value *coprCacheValueMirror) bool

// coprCacheMirror mirrors copr.coprCache (v8.5.8 field order and types).
type coprCacheMirror struct {
	cache                   *ristretto.Cache
	admissionMaxRanges      int
	admissionMaxSize        int
	admissionMinProcessTime time.Duration
}

// coprCacheValueMirror mirrors copr.coprCacheValue (v8.5.8 field order and types).
type coprCacheValueMirror struct {
	Key               []byte
	Data              []byte
	TimeStamp         uint64
	RegionID          uint64
	RegionDataVersion uint64
	PageStart         []byte
	PageEnd           []byte
}

type coprCacheConfig struct {
	Cap    float64 `json:"cap"`
	Ranges uint64  `json:"ranges"`
	Result float64 `json:"result"`
	Ms     uint64  `json:"ms"`
}

func (c coprCacheConfig) toConfig() *config.CoprocessorCache {
	return &config.CoprocessorCache{CapacityMB: c.Cap, AdmissionMaxRanges: c.Ranges,
		AdmissionMaxResultMB: c.Result, AdmissionMinProcessMs: c.Ms}
}

type coprCacheGot struct {
	Data   string  `json:"data"`
	Ts     uint64  `json:"ts"`
	Region uint64  `json:"region"`
	Ver    uint64  `json:"ver"`
	Ps     *string `json:"ps"`
	Pe     *string `json:"pe"`
}

func init() {
	vec.Register(&vec.Domain{
		Name:     "coprcache",
		Seed:     coprCacheSeed,
		Coverage: coprCacheCoverage,
		Blocks:   []string{"D07.4"},
		Exempt: map[string]string{
			"coprCacheValue.Len": "the entry cost: tidb-rs counts the bytes the entry holds, not Go's unsafe.Sizeof formula " +
				"(A3-copr-cache spec §3.4); covered by the tidb-rs unit test cache_value_len",
			"coprCacheValue.String": "debug formatting only (no caller on the read path); covered by the tidb-rs unit test cache_value_len",
		},
		Gzip:     true,
		Generate: coprCacheGenerate,
		Exec:     coprCacheExec,
	})
}

// CoprCacheMinedTests: the Go tests whose cases are replayed as records.
func CoprCacheMinedTests() []string {
	return []string{"TestBuildCacheKey", "TestDisable", "TestAdmission", "TestGetSet", "TestIssue24118"}
}

var coprCacheCoverage = map[string]vec.Coverage{
	"key":     {Min: 200, GoFuncs: []string{"coprCacheBuildKey"}},
	"new":     {Min: 10, GoFuncs: []string{"newCoprCache"}},
	"reqadm":  {Min: 10, GoFuncs: []string{"coprCache.CheckRequestAdmission"}},
	"respadm": {Min: 100, GoFuncs: []string{"coprCache.CheckResponseAdmission"}},
	"getset":  {Min: 20, GoFuncs: []string{"coprCache.Get", "coprCache.Set"}},
}

func coprCacheNew(args json.RawMessage) unsafe.Pointer {
	var c coprCacheConfig
	must(json.Unmarshal(args, &c))
	p, err := coprNewCoprCache(c.toConfig())
	must(err)
	if p == nil {
		panic("coprcache: the config disables the cache")
	}
	return p
}

func coprCacheClose(p unsafe.Pointer) {
	(*coprCacheMirror)(p).cache.Close()
}

func coprCacheExec(op string, args []json.RawMessage) (any, error) {
	switch op {
	case "key":
		var tp int64
		var data string
		var ranges [][2]string
		var paging uint64
		must(json.Unmarshal(args[0], &tp))
		must(json.Unmarshal(args[1], &data))
		must(json.Unmarshal(args[2], &ranges))
		must(json.Unmarshal(args[3], &paging))
		req := &coprocessor.Request{Tp: tp, Data: coprUnhex(data), PagingSize: paging}
		for _, r := range ranges {
			req.Ranges = append(req.Ranges, &coprocessor.KeyRange{Start: coprUnhex(r[0]), End: coprUnhex(r[1])})
		}
		key, err := coprCacheBuildKey(req)
		if err != nil {
			return nil, err
		}
		return coprHex(key), nil
	case "new":
		var c coprCacheConfig
		must(json.Unmarshal(args[0], &c))
		p, err := coprNewCoprCache(c.toConfig())
		if err != nil {
			return nil, err
		}
		if p == nil {
			return "nil", nil
		}
		coprCacheClose(p)
		return "cache", nil
	case "reqadm":
		p := coprCacheNew(args[0])
		defer coprCacheClose(p)
		var n int
		must(json.Unmarshal(args[1], &n))
		return coprCacheCheckRequestAdmission(p, n), nil
	case "respadm":
		p := coprCacheNew(args[0])
		defer coprCacheClose(p)
		var size int
		var ns int64
		var idx uint32
		must(json.Unmarshal(args[1], &size))
		must(json.Unmarshal(args[2], &ns))
		must(json.Unmarshal(args[3], &idx))
		return coprCacheCheckResponseAdmission(p, size, time.Duration(ns), idx), nil
	case "getset":
		p := coprCacheNew(args[0])
		defer coprCacheClose(p)
		var steps [][]json.RawMessage
		must(json.Unmarshal(args[1], &steps))
		out := make([]any, 0, len(steps))
		for _, st := range steps {
			var kind, key string
			must(json.Unmarshal(st[0], &kind))
			must(json.Unmarshal(st[1], &key))
			switch kind {
			case "set":
				var data string
				var ts, region, ver uint64
				var ps, pe *string
				must(json.Unmarshal(st[2], &data))
				must(json.Unmarshal(st[3], &ts))
				must(json.Unmarshal(st[4], &region))
				must(json.Unmarshal(st[5], &ver))
				must(json.Unmarshal(st[6], &ps))
				must(json.Unmarshal(st[7], &pe))
				v := &coprCacheValueMirror{Data: coprUnhex(data), TimeStamp: ts, RegionID: region, RegionDataVersion: ver}
				if ps != nil {
					v.PageStart = append([]byte{}, coprUnhex(*ps)...)
				}
				if pe != nil {
					v.PageEnd = append([]byte{}, coprUnhex(*pe)...)
				}
				ok := coprCacheSet(p, coprUnhex(key), v)
				(*coprCacheMirror)(p).cache.Wait()
				out = append(out, ok)
			case "get":
				v := coprCacheGet(p, coprUnhex(key))
				if v == nil {
					out = append(out, nil)
					continue
				}
				g := coprCacheGot{Data: coprHex(v.Data), Ts: v.TimeStamp, Region: v.RegionID, Ver: v.RegionDataVersion}
				if v.PageStart != nil {
					s := coprHex(v.PageStart)
					g.Ps = &s
				}
				if v.PageEnd != nil {
					s := coprHex(v.PageEnd)
					g.Pe = &s
				}
				out = append(out, g)
			default:
				panic("coprcache: unknown step " + kind)
			}
		}
		return out, nil
	}
	panic("coprcache: unknown op " + op)
}

func coprCacheRandBytes(rng *rand.Rand, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(rng.UintN(256))
	}
	return coprHex(b)
}

func coprCacheGenerate(g *vec.Gen, rng *rand.Rand) {
	// from: pkg/store/copr/coprocessor_cache_test.go TestBuildCacheKey
	g.Add("TestBuildCacheKey", "key", int64(0xAB), "1800200040005a00",
		[][2]string{{"01", "0102"}, {"010102", "010103"}}, uint64(0))
	g.Add("TestBuildCacheKey", "key", int64(0xABCC), "18", [][2]string{}, uint64(0))

	// Boundaries: Tp, key lengths, paging, empty parts.
	for _, tp := range []int64{0, 1, 103, 104, 255, 256, -1} {
		g.Add("sys/tp", "key", tp, "aa", [][2]string{{"61", "62"}}, uint64(0))
	}
	for _, n := range []int{0, 1, 255, 256, 65535, 65536} {
		k := coprHex(make([]byte, n))
		g.Add("sys/startlen", "key", int64(104), "", [][2]string{{k, "ff"}}, uint64(0))
		g.Add("sys/endlen", "key", int64(104), "", [][2]string{{"00", k}}, uint64(0))
	}
	for _, paging := range []uint64{0, 1, 128, 50000} {
		g.Add("sys/paging", "key", int64(103), "0102", [][2]string{{"61", "7a"}}, paging)
		g.Add("sys/paging", "key", int64(103), "", [][2]string{}, paging)
	}
	g.Add("sys/longdata", "key", int64(103), coprCacheRandBytes(rng, 300), [][2]string{{"", ""}}, uint64(64))
	for i := 0; i < 200; i++ {
		nr := rng.IntN(6)
		ranges := make([][2]string, 0, nr)
		for j := 0; j < nr; j++ {
			ranges = append(ranges, [2]string{coprCacheRandBytes(rng, rng.IntN(20)), coprCacheRandBytes(rng, rng.IntN(20))})
		}
		paging := uint64(0)
		if rng.IntN(2) == 0 {
			paging = uint64(rng.IntN(50000) + 1)
		}
		g.Add("rand/key", "key", int64(rng.IntN(300)), coprCacheRandBytes(rng, rng.IntN(64)), ranges, paging)
	}

	// from: TestDisable, TestIssue24118
	for _, c := range []coprCacheConfig{
		{Cap: 0}, {Cap: 0.001}, {Cap: 0.001, Result: 1}, {Cap: 0, Result: 1},
		{Cap: -1, Result: 1, Ms: 5}, {Cap: 1, Result: 0.0000001}, {Cap: 0.0000001, Result: 1},
		{Cap: 1000, Ranges: 500, Result: 10, Ms: 5}, {Cap: 1, Result: -1}, {Cap: 1e-9, Result: 1},
	} {
		src := "TestDisable"
		if c.Cap < 0 {
			src = "TestIssue24118"
		} else if c == (coprCacheConfig{Cap: 1000, Ranges: 500, Result: 10, Ms: 5}) || c.Cap == 1e-9 || c.Result < 0 {
			src = "sys/new"
		}
		g.Add(src, "new", c)
	}

	// from: TestAdmission
	adm := coprCacheConfig{Cap: 1, Result: 1, Ms: 5}
	for _, n := range []int{0, 1000} {
		g.Add("TestAdmission", "reqadm", adm, n)
	}
	adm5 := coprCacheConfig{Cap: 1, Ranges: 5, Result: 1, Ms: 5}
	for _, n := range []int{0, 5, 6} {
		g.Add("TestAdmission", "reqadm", adm5, n)
	}
	for _, n := range []int{1, 499, 500, 501, 100000} {
		g.Add("sys/reqadm", "reqadm", coprCacheConfig{Cap: 1000, Ranges: 500, Result: 10, Ms: 5}, n)
	}
	ms := int64(time.Millisecond)
	for _, c := range []struct {
		size int
		ns   int64
		idx  uint32
	}{
		{0, 0, 0}, {0, 4 * ms, 0}, {0, 5 * ms, 0}, {1, 0, 0}, {1, 4 * ms, 0}, {1, 5 * ms, 0},
		{1024, 5 * ms, 0}, {1024 * 1024, 5 * ms, 0}, {1024*1024 + 1, 5 * ms, 0}, {1024*1024 + 1, 4 * ms, 0},
		{1024, 4 * ms, 1}, {1024, 4 * ms, 51},
	} {
		g.Add("TestAdmission", "respadm", adm, c.size, c.ns, c.idx)
	}
	for _, size := range []int{1, 1024 * 1024, 1024*1024 + 1} {
		for _, ns := range []int64{-1, 0, 1, 1666666, 1666667, 4999999, 5 * ms} {
			for _, idx := range []uint32{0, 1, 2, 50, 51, 1000} {
				g.Add("sys/respadm", "respadm", adm, size, ns, idx)
			}
		}
	}
	for _, ns := range []int64{-1, 0, 1} {
		g.Add("sys/respadm0", "respadm", coprCacheConfig{Cap: 1, Result: 1, Ms: 0}, 10, ns, uint32(0))
		g.Add("sys/respadm0", "respadm", coprCacheConfig{Cap: 1, Result: 1, Ms: 0}, 10, ns, uint32(3))
	}

	// from: TestGetSet
	gs := coprCacheConfig{Cap: 1, Result: 1, Ms: 5}
	set := func(key, data string, ts, region, ver uint64, ps, pe *string) []any {
		return []any{"set", key, data, ts, region, ver, ps, pe}
	}
	get := func(key string) []any { return []any{"get", key} }
	foo, bar := coprHex([]byte("foo")), coprHex([]byte("bar"))
	g.Add("TestGetSet", "getset", gs, [][]any{get(foo), set(foo, bar, 0x123, 0x1, 0x3, nil, nil), get(foo)})
	empty, ab := "", "6162"
	g.Add("sys/getset", "getset", gs, [][]any{
		set(foo, bar, 1, 2, 3, &empty, &ab), get(foo), get(bar),
		set(foo, "ffff", 4, 5, 6, nil, nil), get(foo),
		set(bar, "", 7, 8, 9, &ab, &empty), get(bar), get(foo),
	})
	for i := 0; i < 30; i++ {
		var steps [][]any
		keys := []string{}
		for j := 0; j < 1+rng.IntN(8); j++ {
			keys = append(keys, coprCacheRandBytes(rng, 1+rng.IntN(40)))
		}
		for j := 0; j < 10; j++ {
			k := keys[rng.IntN(len(keys))]
			if rng.IntN(2) == 0 {
				var ps, pe *string
				if rng.IntN(2) == 0 {
					s, e := coprCacheRandBytes(rng, rng.IntN(5)), coprCacheRandBytes(rng, rng.IntN(5))
					ps, pe = &s, &e
				}
				steps = append(steps, set(k, coprCacheRandBytes(rng, 1+rng.IntN(200)),
					rng.Uint64N(1000), rng.Uint64N(10), rng.Uint64N(10), ps, pe))
			} else {
				steps = append(steps, get(k))
			}
		}
		g.Add("rand/getset", "getset", gs, steps)
	}
}
