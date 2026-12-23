using System;
using System.Drawing;
using System.Windows.Forms;
using System.Threading.Tasks;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Net.NetworkInformation;
using System.Linq;
using System.IO;
using Microsoft.Win32;
using QRCoder;

namespace G5TC {
 static class Program {
    [STAThread] static int Main(string[] args){
        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);
        if(args.Contains("--self-test")){
            try{Window.Test();return 0;}catch(Exception e){Console.Error.WriteLine(e);return 1;}
        }
        using(var mutex=new System.Threading.Mutex(true,@"Local\G5TC-Roaming-Agent",out var first)){
            if(!first){MessageBox.Show("Der Agent läuft bereits. Öffne das Symbol neben der Uhr.","G5TC");return 0;}
            try{
                var s=Settings.Load();
                using(var window=new Window(s,args.Contains("--tray")&&s.Profile!=""))Application.Run(window);
                return 0;
            }catch(Exception e){MessageBox.Show("Start fehlgeschlagen. Das Profil wird nicht überschrieben.\n"+e.Message,"G5TC");return 1;}
        }
    }
 }
 sealed class Window:Form {
    const string RunKey=@"Software\Microsoft\Windows\CurrentVersion\Run",Title="G5TC Agent";
    static readonly Color Ink=Color.FromArgb(230,241,252), Muted=Color.FromArgb(167,189,211), Blue=Color.FromArgb(64,193,245), Night=Color.FromArgb(8,17,31);
    readonly Label state,detail,qrHint;
    readonly TextBox profile;
    readonly CheckBox vpn,lockPC,power,login;
    readonly PictureBox qr;
    readonly NotifyIcon tray;
    readonly Timer timer=new Timer{Interval=8000};
    readonly Meter meter=new Meter();
    readonly Settings s;
    readonly string[] ack={"",""},seen={"",""};
    readonly bool[] result=new bool[2];
    bool busy,paused,quit;
    int generation;
    string displayed="";
    Label Note(string t,int x,int y,int w,int h,float size,Color color,bool bold=false){
        var c=new Label{Text=t,ForeColor=color,Font=new Font("Segoe UI",size,bold?FontStyle.Bold:FontStyle.Regular),UseMnemonic=false};
        c.SetBounds(x,y,w,h);Controls.Add(c);return c;
    }
    Button MakeButton(string t,int x,int y,int w,Action action,bool primary=false){
        var c=new Button{Text=t,FlatStyle=FlatStyle.Flat,BackColor=primary?Blue:Color.FromArgb(20,40,61),ForeColor=primary?Night:Blue,Cursor=Cursors.Hand};
        c.FlatAppearance.BorderSize=0;c.SetBounds(x,y,w,40);c.Click+=(a,b)=>action();Controls.Add(c);return c;
    }
    CheckBox Option(string t,int y,bool on){
        var c=new CheckBox{Text=t,Checked=on,ForeColor=Ink};c.SetBounds(28,y,402,30);Controls.Add(c);return c;
    }
    internal Window(Settings config,bool hidden){
        s=config;SuspendLayout();Text=Title;BackColor=Night;ForeColor=Ink;
        Font=new Font("Segoe UI",10);Icon=System.Drawing.Icon.ExtractAssociatedIcon(Application.ExecutablePath);
        AutoScaleDimensions=new SizeF(96,96);AutoScaleMode=AutoScaleMode.Dpi;
        ClientSize=new Size(740,556);AutoScroll=true;StartPosition=FormStartPosition.CenterScreen;
        MaximizeBox=false;FormBorderStyle=FormBorderStyle.FixedSingle;
        Note("G5TC     /     WINDOWS   +   MASTER",26,18,520,24,10,Blue,true);
        state=Note("Einrichtung",24,45,695,42,19,Ink,true);
        detail=Note("Master öffnen und das Profil aus der Netzwerkzentrale übertragen.",26,91,688,44,10,Muted);
        Note("1    Routerprofil einfügen",26,143,380,30,13,Ink,true);
        profile=new TextBox{Text=s.Profile,MaxLength=210,BackColor=Color.FromArgb(20,40,61),ForeColor=Ink,BorderStyle=BorderStyle.FixedSingle,Font=new Font("Consolas",12)};
        profile.SetBounds(28,186,385,30);Controls.Add(profile);
        Note("Master  →  Netzwerkzentrale  →  PCs  →  Routerprofil",26,227,405,32,9,Muted);
        vpn=Option("Unterwegs über Tailscale melden",264,s.VPN);
        login=Option("Bei Windows-Anmeldung starten",298,Registry.GetValue(@"HKEY_CURRENT_USER\"+RunKey,Title,null)!=null);
        lockPC=Option("Sperren durch Master erlauben",332,s.Lock);
        power=Option("Herunterfahren mit Rückfrage erlauben",366,s.Power);
        MakeButton("Speichern und verbinden",28,414,250,Apply,true);
        MakeButton("Pausieren",289,414,124,Pause);
        Note("2    Laptop scannen",452,143,268,30,13,Ink,true);
        qr=new PictureBox{BackColor=Color.White,SizeMode=PictureBoxSizeMode.Zoom,AccessibleName="Öffentlicher Kopplungscode"};
        qr.SetBounds(456,185,246,246);Controls.Add(qr);
        qrHint=Note("",454,440,275,65,9,Muted);
        Note("Meldet Gerätename, System, CPU, freien Speicher, Akku und Standort. Schließen minimiert in die Taskleiste.",26,509,682,42,9,Muted);
        var menu=new ContextMenuStrip();
        menu.Items.Add("Öffnen",null,(a,b)=>OpenWindow());
        menu.Items.Add("Pause / Fortsetzen",null,(a,b)=>Pause());
        menu.Items.Add("Beenden",null,(a,b)=>{quit=true;Close();});
        tray=new NotifyIcon{Icon=Icon,Text=Title,ContextMenuStrip=menu,Visible=true};
        tray.DoubleClick+=(a,b)=>OpenWindow();
        FormClosing+=(a,b)=>{if(!quit&&b.CloseReason==CloseReason.UserClosing){b.Cancel=true;Hide();}};
        FormClosed+=(a,b)=>{quit=true;timer.Stop();timer.Dispose();NetworkChange.NetworkAddressChanged-=Changed;tray.Dispose();menu.Dispose();qr.Image?.Dispose();};
        timer.Tick+=(a,b)=>TickAgent();
        Shown+=(a,b)=>{if(hidden)Hide();NetworkChange.NetworkAddressChanged+=Changed;timer.Start();TickAgent();};
        ResumeLayout(true);
    }
    void OpenWindow(){Show();WindowState=FormWindowState.Normal;Activate();}
    void Changed(object sender,EventArgs args){
        try{BeginInvoke((Action)(()=>{generation++;TickAgent();}));}catch(InvalidOperationException){}
    }
    void Pause(){
        paused=!paused;generation++;
        Controls.OfType<Button>().Last(x=>x.Text=="Pausieren"||x.Text=="Fortsetzen").Text=paused?"Fortsetzen":"Pausieren";
        if(paused)Status("Pausiert","Keine neuen Abfragen bis zum Fortsetzen.");else TickAgent();
    }
    void Apply(){
        try{
            var input=profile.Text.Trim();var sites=Endpoint.Parse(input);
            if(vpn.Checked&&(!sites.Any(x=>Endpoint.Tail(x.Remote))||Route.Discover(sites,true,out var ip)==null||ip=="-"))
                throw new FormatException("Tailscale am Laptop verbinden und das Routerprofil mit Tailscale-Adressen übertragen.");
            if(input!=s.Profile&&!ConfirmProfile(sites))return;
            generation++;
            var updated=new System.Web.Script.Serialization.JavaScriptSerializer();
            var copy=updated.Deserialize<Settings>(updated.Serialize(s));
            copy.Profile=input;copy.Lock=lockPC.Checked;copy.Power=power.Checked;copy.VPN=vpn.Checked;copy.Save();
            s.Profile=input;s.Lock=copy.Lock;s.Power=copy.Power;s.VPN=copy.VPN;
            using(var key=Registry.CurrentUser.CreateSubKey(RunKey)){
                if(login.Checked)key.SetValue(Title,"\""+Application.ExecutablePath+"\" --tray");else key.DeleteValue(Title,false);
            }
            if(paused)Pause();else TickAgent();
        }catch(Exception e){MessageBox.Show(this,e.Message,Title);}
    }
    bool ConfirmProfile(Endpoint[] sites)=>MessageBox.Show(this,"Vergleiche die ersten 12 Zeichen mit Master. Nur das eigene Profil bestätigen.\n\n"+
        string.Join("\n",sites.Select(x=>"Haus "+x.House+"   "+x.Pin.Substring(0,12))),Title,MessageBoxButtons.YesNo,MessageBoxIcon.Question,MessageBoxDefaultButton.Button2)==DialogResult.Yes;
    internal static Bitmap Code(string text){
        using(var g=new QRCodeGenerator())
        using(var d=g.CreateQrCode(text,QRCodeGenerator.ECCLevel.M))
        using(var q=new QRCode(d))return q.GetGraphic(6);
    }
    void DrawPair(string tail){
        string content=s.QR(s.VPN?tail:"-");
        if(content==displayed)return;
        var image=Code(content);var old=qr.Image;qr.Image=image;old?.Dispose();displayed=content;
        qrHint.Text="ID  "+s.ID.Substring(0,12)+"\n"+(s.VPN&&tail!="-"?"Tailscale  "+tail:"Lokale Kopplung")+" · Bei Änderung neu scannen";
    }
    void Status(string title,string msg){
        state.Text=title;detail.Text=msg;tray.Text=(Title+" · "+title).Substring(0,Math.Min(63,Title.Length+3+title.Length));
    }
    static bool Same(Route a,Route b)=>a.Site.House==b.Site.House&&a.Link==b.Link&&a.Source==b.Source;
    static bool Permitted(Reply r,Settings cfg)=>Settings.ValidKey(r.ID)&&((r.Action=="pc-lock"&&cfg.Lock)||(r.Action=="pc-shutdown"&&cfg.Power));
    [DllImport("user32.dll")]static extern bool LockWorkStation();
    bool Shutdown(int gen,Func<bool> valid){
        using(var box=new Form{Text=Title,StartPosition=FormStartPosition.CenterScreen,ClientSize=new Size(450,148),TopMost=true,Font=Font,FormBorderStyle=FormBorderStyle.FixedDialog})
        using(var t=new Timer{Interval=15000}){
            var info=new Label{Text="Master möchte Windows herunterfahren. Jetzt zulassen?\nOhne Zustimmung bleibt der Laptop an.",Left=16,Top=15,Width=420,Height=65};
            var yes=new Button{Text="Herunterfahren",Left=16,Top=90,Width=185,Height=38,DialogResult=DialogResult.Yes};
            var no=new Button{Text="Ablehnen",Left=215,Top=90,Width=170,Height=38,DialogResult=DialogResult.No};
            box.Controls.AddRange(new Control[]{info,no,yes});box.AcceptButton=no;box.CancelButton=no;
            t.Tick+=(a,b)=>box.Close();var watch=Stopwatch.StartNew();t.Start();
            if(box.ShowDialog()!=DialogResult.Yes||watch.ElapsedMilliseconds>15000||quit||paused||gen!=generation||!valid())return false;
            using(var job=Process.Start(new ProcessStartInfo(Path.Combine(Environment.SystemDirectory,"shutdown.exe"),"/s /t 0"){UseShellExecute=false,CreateNoWindow=true}))
                return job!=null&&job.WaitForExit(2000)&&job.ExitCode==0;
        }
    }
    async void TickAgent(){
        if(busy||paused||quit)return;
        busy=true;int gen=generation;
        try{
            var sites=s.Profile==""?new Endpoint[0]:Endpoint.Parse(s.Profile);
            var routes=Route.Discover(sites,s.VPN,out var tail);
            DrawPair(tail);
            if(sites.Length==0)return;
            if(routes.Length==0){Status("Außer Haus · offline","Kein passender Zugang. Zuletzt "+Last());return;}
            foreach(var route in routes){
                var house=route.Site.House;int i=house=="1"?0:1;
                string body=meter.Body(s,route,ack[i],result[i]);
                Reply r;
                try{r=await Task.Run(()=>Transport.Poll(route,s,body));}
                catch{if(gen!=generation||quit)return;continue;}
                bool valid()=>Route.Discover(sites,s.VPN,out _).Any(x=>Same(route,x));
                if(gen!=generation||quit||paused||!valid())return;
                ack[i]="";
                if(!route.Remote&&s.Move(house))s.Save();
                Status(route.Remote?"Unterwegs · via Haus "+house:"Haus "+house+" · "+route.Link,
                    "Verbunden um "+DateTime.Now.ToString("HH:mm:ss")+"   ·   "+(route.Remote?"Zuletzt "+Last():s.Previous==""?"Erster Standort":"Vorher Haus "+s.Previous));
                if(!Settings.ValidKey(r.ID)||seen[i]==r.ID)return;
                seen[i]=ack[i]=r.ID;result[i]=false;
                if(Permitted(r,s))result[i]=r.Action=="pc-lock"?LockWorkStation():Shutdown(gen,valid);
                return;
            }
            Status("Verbindung ausstehend","Routerprofil und Kopplung prüfen. Der Agent versucht es erneut.");
        }catch(Exception e){if(!quit&&!paused)Status("Prüfung fehlgeschlagen",e.Message);}
        finally{busy=false;if(gen!=generation&&!quit&&!paused)BeginInvoke((Action)TickAgent);}
    }
    string Last()=>s.Last==""?"kein Haus erkannt":"Haus "+s.Last;
    internal static void Test(){
        var s=Settings.Fresh();var id=s.ID;
        var p=Endpoint.Parse("G5P1|"+Settings.Hash(s.Key1)+"|-|"+Settings.Hash(s.Key2)+"|100.84.2.4");
        if(!Route.Match(p[0],"192.168.8.1","192.168.8.19")||Route.Match(p[1],"192.168.8.1","192.168.8.19")||
            !Route.Match(p[1],"192.168.254.1","192.168.254.8")||Endpoint.Tail("10.0.0.1")||!s.Move("1")||!s.Move("2")||s.Previous!="1"||id!=s.ID)throw new Exception("roaming");
        var r=new Reply{Action="pc-lock",ID=id};if(Permitted(r,s))throw new Exception("opt-in");s.Lock=true;
        if(!Permitted(r,s))throw new Exception("lock");r.Action="pc-shell";if(Permitted(r,s))throw new Exception("allowlist");
        using(var q=Code(s.QR("-")))if(q.Width<120)throw new Exception("QR");
        var b=new byte[]{1,2,3};
        if(!System.Security.Cryptography.ProtectedData.Unprotect(System.Security.Cryptography.ProtectedData.Protect(b,null,System.Security.Cryptography.DataProtectionScope.CurrentUser),null,System.Security.Cryptography.DataProtectionScope.CurrentUser).SequenceEqual(b))throw new Exception("storage");
        var m=new Meter();if(!m.Body(s,new Route{Site=p[1],Link="LAN"},"",false).Contains(id))throw new Exception("telemetry");
    }
 }
}
