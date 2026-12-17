package main

import (
    "context"
    "encoding/json"
    "fmt"
    "net/http"
    "net/http/httptest"
    "strconv"
    "testing"
    "time"
)

func TestQueryNames(t *testing.T) {
    var rows []aghQueryRow
    err := json.Unmarshal([]byte(`[
        {"question":{"name":"api.example","type":"A","host":"wrong.example"}},
        {"question":{"name":" ","host":"legacy.example"}},
        {"question":{"name":"xn--bcher-kva.example","unicode_name":"bücher.example"}},
        {"question":{"type":"A"}}
    ]`), &rows)
    if err != nil { t.Fatal(err) }
    for i, want := range []string{"api.example","legacy.example","xn--bcher-kva.example",""} {
        if got := rows[i].query().Domain; got != want { t.Errorf("row %d: %q, want %q",i,got,want) }
    }
}

func probeGroup(at time.Time) []dnsQuery {
    var rows []dnsQuery
    for _, client := range []string{"fe80::1%br-lan","fe80::1","192.168.254.1","192.168.254.1"} {
        rows = append(rows, dnsQuery{Time:at.Format(time.RFC3339Nano), Client:client,
            Domain:"check.example",Type:"A",Status:"NOERROR",Reason:"NotFilteredNotFound"})
        at = at.Add(-time.Millisecond)
    }
    return rows
}

func TestQueryCompactionKeepsClientsAndFailures(t *testing.T) {
    now := time.Unix(1700000000,0)
    rows := probeGroup(now)
    client := rows[0]
    client.Client = "fe80::2"
    rows = append(rows, client)
    rows = append(rows, probeGroup(now.Add(-10*time.Second))...)
    rows = append(rows,client)
    failed := rows[0]
    failed.Status = "SERVFAIL"
    rows = append(rows,failed)
    rows = append(rows,probeGroup(now.Add(-20*time.Second))[:2]...)
    got := compactRouterChecks(rows,tc())
    if len(got)!=7 || got[2]!=client || got[3]!=client || got[4]!=failed {
        t.Fatalf("unexpected rows: %+v",got)
    }
    for _, mutate := range []func(*dnsQuery){
        func(r *dnsQuery){r.Client="192.168.254.33"},
        func(r *dnsQuery){r.Time=now.Add(-3*time.Second).Format(time.RFC3339Nano)},
        func(r *dnsQuery){r.Domain="other.example"},
        func(r *dnsQuery){r.Reason="FilteredBlackList"},
        func(r *dnsQuery){r.Type="AAAA"},
    } {
        batch:=probeGroup(now)
        mutate(&batch[0])
        if len(compactRouterChecks(batch,tc()))!=4 { t.Fatal("unrelated query hidden") }
    }
}

func TestClientAfterChecksAndPageBoundary(t *testing.T) {
    now:=time.Unix(1700000000,0)
    var source []aghQueryRow
    for i:=0;i<50;i++ {
        for _,q := range probeGroup(now.Add(-time.Duration(i)*10*time.Second)) {
            row:=aghQueryRow{Client:q.Client,Time:q.Time,Status:q.Status,Reason:q.Reason}
            row.Question.Name=q.Domain
            row.Question.Type=q.Type
            source=append(source,row)
        }
    }
    for i:=0;i<90;i++ {
        row:=aghQueryRow{Client:"192.168.254.42"}
        row.Question.Name=fmt.Sprintf("client%d.example",i)
        source=append(source,row)
    }
    s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
        values:=r.URL.Query()
        offset,_:=strconv.Atoi(values.Get("offset"))
        limit,_:=strconv.Atoi(values.Get("limit"))
        if offset<0 || offset>len(source) || limit<=0 { t.Error("bad page");w.WriteHeader(400);return }
        json.NewEncoder(w).Encode(map[string]any{"data":source[offset:min(len(source),offset+limit)]})
    }))
    defer s.Close()
    a:=newAGHClient(aghCredentials{})
    a.origin=s.URL
    a.site=tc()
    var all []dnsQuery
    for _,off:=range []int{0,40,80} {
        result,err:=a.read(context.Background(),dnsRequest{House:"2",View:"queries",Offset:off})
        if err!=nil || result.HasMore!=(off<80) { t.Fatal(off,err,result.HasMore) }
        all=append(all,result.Queries...)
    }
    if len(all)!=92 { t.Fatal(len(all)) }
    for i,r:=range all[2:] {
        if r.Domain!=fmt.Sprintf("client%d.example",i) || r.Client!="192.168.254.42" { t.Fatal(i,r) }
    }
    raw,err:=a.read(context.Background(),dnsRequest{House:"2",View:"queries",Search:"check.example"})
    if err!=nil || len(raw.Queries)!=40 || raw.Queries[39].Domain!="check.example" { t.Fatal(err,raw) }
}
