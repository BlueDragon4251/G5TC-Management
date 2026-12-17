package main

import (
    "context"
    "net/netip"
    "net/url"
    "strconv"
    "strings"
    "time"
)

// Keep the existing peer and Android response schema. Older AdGuard Home
// versions use host. Current versions use name (the ASCII form for IDNs).
type aghQueryRow struct {
    Time, Client, Reason, Status string
    Question struct {
        Name, Host, Type string
    }
}

func (row aghQueryRow) query() dnsQuery {
    name := strings.TrimSpace(row.Question.Name)
    if name == "" {
        name = strings.TrimSpace(row.Question.Host)
    }
    return dnsQuery{
        Time: short(row.Time, 64), Domain: short(name, 253),
        Type: short(row.Question.Type, 20), Client: short(row.Client, 128),
        Reason: short(row.Reason, 80), Status: short(row.Status, 40),
    }
}

func (a *aghClient) queryRows(ctx context.Context, term string, offset, limit int) ([]dnsQuery, error) {
    var data struct{ Data []aghQueryRow }
    values := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
    if term != "" {
        values.Set("search", term)
    }
    if err := a.call(ctx, "GET", "/querylog", values, nil, &data); err != nil {
        return nil, err
    }
    rows := make([]dnsQuery, 0, len(data.Data))
    for i, d := range data.Data {
        if i >= limit { break }
        rows = append(rows, d.query())
    }
    return rows, nil
}

// dnsprobe asks the same A question over TCP and UDP on each local DNS
// endpoint. Only compact successful four-query groups. Never assume that
// an arbitrary link-local address is the router. Retain the newest sample
// for each address and domain, and leave all explicit searches intact.
func compactRouterChecks(rows []dnsQuery, c config) []dnsQuery {
    if !c.Gateway.Is4() || !c.V6.Is6() { return rows }
    type key struct{ domain, reason string }
    type group struct {
        start time.Time
        v4, v6 []int
    }
    groups := make(map[key]*group)
    seen := make(map[key]bool)
    skip := make([]bool, len(rows))
    for i, r := range rows {
        if r.Type != "A" || r.Status != "NOERROR" || r.Domain == "" ||
            (r.Reason != "NotFilteredNotFound" && r.Reason != "NotFiltered") { continue }
        addr, err := netip.ParseAddr(r.Client)
        if err != nil { continue }
        addr = addr.WithZone("").Unmap()
        if addr != c.Gateway && addr != c.V6 { continue }
        t, err := time.Parse(time.RFC3339Nano, r.Time)
        if err != nil { continue }
        k := key{r.Domain, r.Reason}
        g := groups[k]
        if g == nil || g.start.Sub(t).Abs() > time.Second {
            g = &group{start:t}
            groups[k] = g
        }
        if addr == c.Gateway {
            g.v4 = append(g.v4, i)
        } else {
            g.v6 = append(g.v6, i)
        }
        if len(g.v4) == 2 && len(g.v6) == 2 {
            skip[g.v4[1]], skip[g.v6[1]] = true, true
            if seen[k] { skip[g.v4[0]], skip[g.v6[0]] = true, true }
            seen[k] = true
            delete(groups, k)
        }
    }
    out := rows[:0]
    for i, r := range rows {
        if !skip[i] { out = append(out, r) }
    }
    return out
}

// Compact a fixed prefix, then translate the visible offset back to a
// raw offset beyond it. At most two bounded requests per page. Never
// change the AdGuard log, statistics, probe schedule or DNS rules.
func (a *aghClient) queryPage(ctx context.Context, q dnsRequest) ([]dnsQuery, bool, error) {
    const prefix = 240
    rows := []dnsQuery{}
    rawOffset := q.Offset
    if q.Search == "" && a.site.Gateway.Is4() && a.site.V6.Is6() {
        recent, err := a.queryRows(ctx, "", 0, prefix)
        if err != nil { return nil, false, err }
        full := len(recent) == prefix
        recent = compactRouterChecks(recent, a.site)
        if q.Offset < len(recent) {
            rows = recent[q.Offset:]
        }
        if !full || len(rows) > queryLimit {
            return querySlice(rows, q.Offset)
        }
        rawOffset = prefix + max(0, q.Offset-len(recent))
    }
    tail, err := a.queryRows(ctx, q.Search, rawOffset, queryLimit+1-len(rows))
    if err != nil { return nil, false, err }
    return querySlice(append(rows, tail...), q.Offset)
}

func querySlice(rows []dnsQuery, offset int) ([]dnsQuery, bool, error) {
    more := len(rows) > queryLimit && offset+queryLimit <= 1000
    return rows[:min(len(rows), queryLimit)], more, nil
}
