package main
import (
 "context"
 "fmt"
 "io"
 "net/http"
 "time"
)

// User initiated only. Do not follow redirects, forward credentials, or
// upload any device data. Two samples per direction, 20 MiB payload total.
type probeResult struct{
 Running bool
 At int64
 Down,Up,LimitDown,LimitUp int
 Error string
}
type zeroSource struct{}
func (zeroSource) Read(b []byte)(int,error){clear(b);return len(b),nil}

func sampleRate(bytes int64,elapsed time.Duration)int{
 if bytes<=0||elapsed<5*time.Millisecond{return 0}
 return min(2353,int(float64(bytes)*8/elapsed.Seconds()/1e6))
}
func probeSummary(d1,d2,u1,u2 int)probeResult{
 d,u:=min(d1,d2),min(u1,u2)
 if d<3||u<3{return probeResult{Error:"Zu wenig Durchsatz für ein belastbares Limit. Werte manuell prüfen."}}
 return probeResult{Down:d,Up:u,LimitDown:min(2000,d*85/100),LimitUp:min(2000,u*85/100)}
}
func probePart(ctx context.Context,c *http.Client,upload bool,size int64)(int,error){
 const origin="https://speed.cloudflare.com"
 method,url:="GET",fmt.Sprintf("%s/__down?bytes=%d&g5tc=%d",origin,size,time.Now().UnixNano())
 var body io.Reader
 if upload{method="POST";url=origin+"/__up";body=io.LimitReader(zeroSource{},size)}
 req,e:=http.NewRequestWithContext(ctx,method,url,body);if e!=nil{return 0,e}
 if upload{req.ContentLength=size;req.Header.Set("Content-Type","application/octet-stream")}
 req.Header.Set("Cache-Control","no-store")
 req.Header.Set("Accept-Encoding","identity")
 start:=time.Now()
 res,e:=c.Do(req);if e!=nil{return 0,e}
 defer res.Body.Close()
 if res.StatusCode<200||res.StatusCode>=300{return 0,fmt.Errorf("http %d",res.StatusCode)}
 maxBytes:=size;if upload{maxBytes=16384}
 n,e:=io.Copy(io.Discard,io.LimitReader(res.Body,maxBytes+1))
 if e!=nil||n>maxBytes||(!upload&&n!=size){return 0,fmt.Errorf("incomplete sample")}
 return sampleRate(size,time.Since(start)),nil
}
func measureLine()probeResult{
 ctx,cancel:=context.WithTimeout(context.Background(),45*time.Second);defer cancel()
 transport:=&http.Transport{DisableCompression:true,TLSHandshakeTimeout:6*time.Second,MaxResponseHeaderBytes:32768}
 defer transport.CloseIdleConnections()
 c:=&http.Client{Transport:transport,Timeout:15*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
 rates:=[4]int{}
 for i:=range rates{
  size:=int64(8<<20);if i>=2{size=2<<20}
  v,e:=probePart(ctx,c,i>=2,size)
  if e!=nil{return probeResult{Error:"Kurztest fehlgeschlagen · Anschluss und Zeit prüfen oder manuell eintragen"}}
  rates[i]=v
 }
 return probeSummary(rates[0],rates[1],rates[2],rates[3])
}
