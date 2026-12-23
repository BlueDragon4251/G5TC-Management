using System;
using System.IO;
using System.Linq;
using System.Net;
using System.Net.NetworkInformation;
using System.Net.Sockets;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;
using System.Web.Script.Serialization;
using System.Windows.Forms;

namespace G5TC {
 public sealed class Settings {
    public string Key1,Key2,Profile="",Last="",Previous="";
    public bool Lock,Power,VPN;
    internal static readonly string Folder=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"G5TC","Roaming");
    static readonly string FileName=Path.Combine(Folder,"profile.bin");
    internal static string Hex(byte[] b)=>BitConverter.ToString(b).Replace("-","").ToLowerInvariant();
    internal static string Hash(string s){using(var h=SHA256.Create())return Hex(h.ComputeHash(Encoding.ASCII.GetBytes(s)));}
    internal static bool ValidKey(string s)=>s!=null&&Regex.IsMatch(s,@"\A[0-9a-f]{64}\z");
    static string Generate(){
        var b=new byte[32];using(var g=RandomNumberGenerator.Create())g.GetBytes(b);return Hex(b);
    }
    internal static Settings Fresh()=>new Settings{Key1=Generate(),Key2=Generate()};
    internal string ID=>Hash("g5pc1|"+Hash(Key1)+"|"+Hash(Key2));
    internal string QR(string tail)=>"G5L1|"+Hash(Key1)+"|"+Hash(Key2)+"|"+(Endpoint.Tail(tail)?tail:"-");
    internal static Settings Load(){
        if(!File.Exists(FileName)){var initial=Fresh();initial.Save();return initial;}
        var bytes=ProtectedData.Unprotect(File.ReadAllBytes(FileName),null,DataProtectionScope.CurrentUser);
        var s=new JavaScriptSerializer().Deserialize<Settings>(Encoding.UTF8.GetString(bytes));
        if(!ValidKey(s.Key1)||!ValidKey(s.Key2)||s.Key1==s.Key2)throw new InvalidDataException();
        if(s.Profile!="")Endpoint.Parse(s.Profile);
        return s;
    }
    internal void Save(){
        Directory.CreateDirectory(Folder);
        var b=Encoding.UTF8.GetBytes(new JavaScriptSerializer().Serialize(this));
        var tmp=FileName+"."+Guid.NewGuid().ToString("N");
        try{
            File.WriteAllBytes(tmp,ProtectedData.Protect(b,null,DataProtectionScope.CurrentUser));
            if(File.Exists(FileName))File.Replace(tmp,FileName,null);else File.Move(tmp,FileName);
        }finally{if(File.Exists(tmp))File.Delete(tmp);}
    }
    internal bool Move(string h){
        if(h==Last||!(h=="1"||h=="2"))return false;
        Previous=Last;Last=h;return true;
    }
 }
 internal sealed class Endpoint {
    internal string House,Pin,Remote;
    internal string Gateway=>House=="1"?"192.168.8.1":"192.168.254.1";
    internal static bool Tail(string s){
        IPAddress ip;if(!IPAddress.TryParse(s,out ip)||ip.AddressFamily!=AddressFamily.InterNetwork||ip.ToString()!=s)return false;
        var b=ip.GetAddressBytes();return b[0]==100&&b[1]>=64&&b[1]<128;
    }
    internal static Endpoint[] Parse(string input){
        var f=input.Trim().Split('|');
        if(f.Length!=5||f[0]!="G5P1"||f[1]==f[3]||!Settings.ValidKey(f[1])||!Settings.ValidKey(f[3])||
            (f[2]!="-"&&!Tail(f[2]))||(f[4]!="-"&&!Tail(f[4]))||(f[2]!="-"&&f[2]==f[4]))
            throw new FormatException("Das Profil muss beide gültigen Router-Fingerabdrücke enthalten.");
        return new[]{new Endpoint{House="1",Pin=f[1],Remote=f[2]},new Endpoint{House="2",Pin=f[3],Remote=f[4]}};
    }
 }
 internal sealed class Route {
    internal Endpoint Site;
    internal string Source,Link;
    internal bool Remote=>Link=="Tailscale";
    internal string Address=>Remote?Site.Remote:Site.Gateway;
    internal static bool Match(Endpoint e,string gateway,string address){
        return gateway==e.Gateway&&address.StartsWith(gateway.Substring(0,gateway.LastIndexOf('.')+1),StringComparison.Ordinal)
            &&IPAddress.TryParse(address,out var ip)&&address==ip.ToString()&&ip.AddressFamily==AddressFamily.InterNetwork&&ip.GetAddressBytes()[3]>=2&&ip.GetAddressBytes()[3]<254;
    }
    internal static Route[] Discover(Endpoint[] sites,bool allowVpn,out string tail){
        tail="-";
        var found=new System.Collections.Generic.List<Route>();
        foreach(var nic in NetworkInterface.GetAllNetworkInterfaces().Where(n=>n.OperationalStatus==OperationalStatus.Up)){
            try{
                var info=nic.GetIPProperties();
                var isTail=nic.Description.IndexOf("Tailscale",StringComparison.OrdinalIgnoreCase)>=0||nic.Name.Equals("Tailscale",StringComparison.OrdinalIgnoreCase);
                foreach(var a in info.UnicastAddresses.Where(x=>x.Address.AddressFamily==AddressFamily.InterNetwork)){
                    var ip=a.Address.ToString();
                    if(isTail){if(Endpoint.Tail(ip))tail=ip;continue;}
                    bool wifi=nic.NetworkInterfaceType==NetworkInterfaceType.Wireless80211;
                    if(!wifi&&nic.NetworkInterfaceType!=NetworkInterfaceType.Ethernet&&nic.NetworkInterfaceType!=NetworkInterfaceType.GigabitEthernet)continue;
                    foreach(var s in sites)if(info.GatewayAddresses.Any(g=>Match(s,g.Address.ToString(),ip)))
                        found.Add(new Route{Site=s,Source=ip,Link=wifi?"WLAN":"LAN"});
                }
            }catch(NetworkInformationException){}
        }
        if(found.Count==0&&allowVpn&&tail!="-")
            foreach(var e in sites)if(Endpoint.Tail(e.Remote))found.Add(new Route{Site=e,Source=tail,Link="Tailscale"});
        return found.OrderBy(x=>x.Link=="LAN"?0:1).ToArray();
    }
 }
 public sealed class Reply { public string House,Action,ID; }
 internal sealed class Meter {
    [DllImport("kernel32.dll")] static extern bool GetSystemTimes(out ulong idle,out ulong kernel,out ulong user);
    [StructLayout(LayoutKind.Sequential)] struct Mem {
        public uint Size,Load;
        public ulong Total,Available,Page,FreePage,Virtual,FreeVirtual,Extended;
    }
    [DllImport("kernel32.dll")] static extern bool GlobalMemoryStatusEx(ref Mem s);
    ulong oldIdle,oldTime;
    internal int Cpu(){
        if(!GetSystemTimes(out var idle,out var kernel,out var user))return -1;
        ulong now=kernel+user;
        int value=oldTime==0||now<=oldTime||idle<oldIdle?-1:(int)Math.Max(0,Math.Min(100,Math.Round(100.0-100.0*(idle-oldIdle)/(now-oldTime))));
        oldIdle=idle;oldTime=now;return value;
    }
    internal string Body(Settings s,Route route,string ack,bool ok){
        var m=new Mem{Size=(uint)Marshal.SizeOf(typeof(Mem))};GlobalMemoryStatusEx(ref m);
        var drive=new DriveInfo(Path.GetPathRoot(Environment.SystemDirectory));
        var power=SystemInformation.PowerStatus;
        int battery=power.BatteryChargeStatus==BatteryChargeStatus.Unknown||power.BatteryChargeStatus.HasFlag(BatteryChargeStatus.NoSystemBattery)||power.BatteryLifePercent<0||power.BatteryLifePercent>1?-1:(int)Math.Round(power.BatteryLifePercent*100);
        string name=Regex.Replace(Environment.MachineName,"[^A-Za-z0-9._-]","-");
        var os=Environment.OSVersion.Version;
        string label=(os.Build>=22000?"Windows-11-":"Windows-10-")+os.Build;
        long ram=(long)(m.Available>>20),free=drive.AvailableFreeSpace>>20;
        var json=new JavaScriptSerializer();
        return json.Serialize(new{ID=s.ID,Name=name,OS=label,Link=route.Link,Previous=route.Remote?s.Last:s.Last==route.Site.House?s.Previous:s.Last,
            CPU=Cpu(),Battery=battery,Charging=power.PowerLineStatus==PowerLineStatus.Online,
            RAMMiB=ram,TotalMiB=(long)(m.Total>>20),FreeMiB=free,Ack=ack,OK=ok,Lock=s.Lock,Power=s.Power});
    }
 }
 internal static class Transport {
    internal static Reply Poll(Route route,Settings s,string text){
        var site=route.Site;
        var uri="https://"+route.Address+(route.Remote?":9445":":9443")+"/v1/pc/roam";
        var req=(HttpWebRequest)WebRequest.Create(uri);
        req.Method="POST";req.Timeout=5500;req.ReadWriteTimeout=5500;req.Proxy=null;req.KeepAlive=false;
        req.AllowAutoRedirect=false;req.ContentType="application/json";req.ServicePoint.Expect100Continue=false;
        req.ServicePoint.BindIPEndPointDelegate=(sp,remote,retry)=>retry==0?new IPEndPoint(IPAddress.Parse(route.Source),0):throw new WebException("Netz gewechselt");
        req.ServerCertificateValidationCallback=(sender,cert,chain,errors)=>{
            if(cert==null)return false;
            using(var leaf=new System.Security.Cryptography.X509Certificates.X509Certificate2(cert))
            using(var hash=SHA256.Create()){
                return DateTime.Now>=leaf.NotBefore&&DateTime.Now<=leaf.NotAfter&&Settings.Hex(hash.ComputeHash(leaf.RawData))==site.Pin;
            }
        };
        req.Headers["X-Home-Protect"]="1";
        req.Headers["Authorization"]="Bearer "+(site.House=="1"?s.Key1:s.Key2);
        var bytes=Encoding.UTF8.GetBytes(text);req.ContentLength=bytes.Length;
        using(var stream=req.GetRequestStream())stream.Write(bytes,0,bytes.Length);
        using(var resp=(HttpWebResponse)req.GetResponse())
        using(var reader=new StreamReader(resp.GetResponseStream())){
            if(resp.StatusCode!=HttpStatusCode.OK)throw new InvalidDataException();
            var buffer=new char[2049];var n=reader.ReadBlock(buffer,0,buffer.Length);
            if(n>=buffer.Length)throw new InvalidDataException();
            var reply=new JavaScriptSerializer().Deserialize<Reply>(new string(buffer,0,n));
            if(reply==null|| reply.House!=site.House)throw new InvalidDataException();
            return reply;
        }
    }
 }
}
