package main

import (
 "crypto/ed25519"
 "crypto/tls"
 "crypto/rand"
 "database/sql"
 _ "embed"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "log"
 "net"
 "net/http"
 "net/netip"
 "os"
 "path/filepath"
 "strconv"
 "strings"
 "time"

 "overhaulaxis/internal/iam"
 "golang.org/x/crypto/bcrypt"
 "gopkg.in/yaml.v3"
 _ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string
//go:embed index.html
var page []byte
//go:embed workspace.html
var workspace []byte
//go:embed static/ui.css
var uiCSS []byte
//go:embed static/ui.js
var uiJS []byte
type Config struct {
 Host string `yaml:"host"`
 Port int `yaml:"port"`
 Whitelist []string `yaml:"host_whitelist"`
 Origins []string `yaml:"allowed_origins"`
 Database string `yaml:"database"`
 TLSCert string `yaml:"tls_cert"`
 TLSKey string `yaml:"tls_key"`
 AllowInsecureLAN bool `yaml:"allow_insecure_lan"`
}
type App struct { db *sql.DB; cfg Config; key ed25519.PrivateKey; verifier *iam.Verifier; nets []netip.Prefix; started time.Time }
var policy=map[string][]string{
 "admin":{"*"},
 "plant_director":{"project:read","project:approve","job:read","job:accept","contract:read"},
 "deputy":{"project:read","project:approve","job:read","job:accept","contract:read"},
 "manager":{"project:read","job:read","job:plan","job:actual","job:accept","contract:read"},
 "supervisor":{"project:read","job:read","job:actual","contract:read"},
 "staff":{"project:read","job:read","job:actual","contract:read"},
}
type User struct { Username string `json:"username"`; Name string `json:"name"`; Role string `json:"role"`; Scope string `json:"scope"` }
type Cell struct { Day string `json:"day"`; Kind string `json:"kind"`; Raw string `json:"raw"` }
type Job struct { No string `json:"no"`; Equipment string `json:"equipment"`; Content string `json:"content"`; Contractor string `json:"contractor"`; Supervisor string `json:"supervisor"`; Force string `json:"force"`; SourceRow int `json:"source_row"`; Cells []Cell `json:"cells"` }
type Package struct { Name string `json:"name"`; Department string `json:"department"`; Capacity int `json:"capacity"`; Start string `json:"start"`; End string `json:"end"`; Metadata string `json:"metadata"`; Jobs []Job `json:"jobs"` }
type Project struct { Title string `json:"title"`; Source string `json:"source"`; SourceHash string `json:"source_hash"`; Start string `json:"start"`; End string `json:"end"`; Revision string `json:"revision"`; Packages []Package `json:"packages"` }
type Bundle struct { Projects []Project `json:"projects"` }
func check(e error) {if e!=nil {desktopError(e);os.Exit(1)}}
func random(n int) string { b:=make([]byte,n); _,e:=rand.Read(b);check(e);return hex.EncodeToString(b)}
func config() Config {
 c:=Config{Host:"127.0.0.1",Port:8097,Whitelist:[]string{"127.0.0.1/32","::1/128"},Origins:[]string{"http://127.0.0.1:8097","http://localhost:8097"},Database:"data/overhaulaxis.db"}
 b,e:=os.ReadFile("config.yaml");if os.IsNotExist(e){b,e=yaml.Marshal(c);check(e);check(os.WriteFile("config.yaml",b,0600));return c};check(e)
 d:=yaml.NewDecoder(strings.NewReader(string(b)));d.KnownFields(true);check(d.Decode(&c));if c.Port<1||c.Port>65535||c.Host==""||len(c.Whitelist)==0||c.Database=="" {check(errors.New("invalid server config"))};return c
}
func main(){
 exe,e:=os.Executable();check(e);check(os.Chdir(filepath.Dir(exe)))
 logPath:=filepath.Join(filepath.Dir(exe),"overhaulaxis.log");lf,e:=os.OpenFile(logPath,os.O_CREATE|os.O_APPEND|os.O_WRONLY,0600);check(e);defer lf.Close();log.SetOutput(io.MultiWriter(lf,os.Stderr))
 if len(os.Args)>1&&os.Args[1]=="--version"{fmt.Println("OverhaulAxis 0.4.0");return}
 c:=config();check(os.MkdirAll(filepath.Dir(c.Database),0700));db,e:=sql.Open("sqlite",c.Database);check(e);db.SetMaxOpenConns(1);defer db.Close()
 _,e=db.Exec("PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; "+schema);check(e)
 var count int;check(db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count))
 if count==0 {pw:=random(16);hash,e:=bcrypt.GenerateFromPassword([]byte(pw),12);check(e);_,e=db.Exec("INSERT INTO users(username,name,role,scope,password_hash) VALUES('admin','Administrator','admin','*',?)",string(hash));check(e);check(os.WriteFile("bootstrap-password.txt",[]byte(pw+"\n"),0600));log.Print("First-run password saved in bootstrap-password.txt. Change it and delete the file.")}
 // Local issuer key is ephemeral: restart invalidates access tokens. No secret in YAML.
 pub,key,e:=ed25519.GenerateKey(rand.Reader);check(e);ver,e:=iam.NewVerifier(base64.RawURLEncoding.EncodeToString(pub),c.Origins,policy,nil);check(e)
 a:=&App{db:db,cfg:c,key:key,verifier:ver,started:time.Now()}
 for _,s:=range c.Whitelist{p,e:=netip.ParsePrefix(s);if e!=nil {ip,e:=netip.ParseAddr(s);check(e);p=netip.PrefixFrom(ip,ip.BitLen())};a.nets=append(a.nets,p)}
 if len(os.Args)==3&&os.Args[1]=="--import"{f,e:=os.Open(os.Args[2]);check(e);defer f.Close();var b Bundle;check(json.NewDecoder(io.LimitReader(f,64<<20)).Decode(&b));n,e:=a.importBundle(b,"local-cli");check(e);fmt.Printf("Imported %d projects\n",n);return}
 if c.TLSCert==""&&c.TLSKey==""&&!c.AllowInsecureLAN&&c.Host!="127.0.0.1"&&c.Host!="::1"&&c.Host!="localhost"{check(errors.New("LAN binding requires TLS or explicit allow_insecure_lan: true (isolated pilot only)"))}
 srv:=&http.Server{Addr:net.JoinHostPort(c.Host,strconv.Itoa(c.Port)),Handler:http.HandlerFunc(a.serve),ReadHeaderTimeout:5*time.Second,ReadTimeout:90*time.Second,WriteTimeout:90*time.Second,IdleTimeout:60*time.Second,MaxHeaderBytes:1<<20}
 log.Printf("OverhaulAxis http(s)://%s",srv.Addr)
 ln,e:=net.Listen("tcp",srv.Addr);check(e);defer ln.Close()
 scheme:="http";if c.TLSCert!=""||c.TLSKey!=""{scheme="https";cert,e:=tls.LoadX509KeyPair(c.TLSCert,c.TLSKey);check(e);ln=tls.NewListener(ln,&tls.Config{Certificates:[]tls.Certificate{cert},MinVersion:tls.VersionTLS12,NextProtos:[]string{"http/1.1"}})}
 browserHost:=c.Host;if browserHost=="0.0.0.0"||browserHost=="::"{browserHost="localhost"}
 url:=scheme+"://"+net.JoinHostPort(browserHost,strconv.Itoa(c.Port))+"/"
 dataDir,e:=filepath.Abs(filepath.Dir(c.Database));check(e)
 check(runDesktop(srv,ln,url,dataDir,logPath,true))
}
func out(w http.ResponseWriter,v any){w.Header().Set("Content-Type","application/json");json.NewEncoder(w).Encode(v)}
func fail(w http.ResponseWriter,n int,s string){w.WriteHeader(n);out(w,map[string]string{"error":s})}
func read(w http.ResponseWriter,r *http.Request,v any)bool{if e:=json.NewDecoder(http.MaxBytesReader(w,r.Body,64<<20)).Decode(v);e!=nil{fail(w,400,"invalid JSON");return false};return true}
func (a *App) audit(actor,action,resource,detail string){if _,e:=a.db.Exec("INSERT INTO audit(actor,action,resource,detail) VALUES(?,?,?,?)",actor,action,resource,detail);e!=nil{log.Print(e)}}
func (a *App) token(u User,sid string,expires int64)string{enc:=base64.RawURLEncoding.EncodeToString; b,_:=json.Marshal(iam.Claims{Sub:u.Username,Role:u.Role,Name:u.Name,Sid:sid,Exp:expires,AMR:[]string{"pwd"},Scopes:strings.Split(u.Scope,",")});v:=enc([]byte(`{"alg":"EdDSA","typ":"JWT"}`))+"."+enc(b);return v+"."+enc(ed25519.Sign(a.key,[]byte(v)))}
func (a *App) auth(r *http.Request)(User,string,error){var u User; var t string;if s:=r.Header.Get("Authorization");strings.HasPrefix(s,"Bearer "){t=strings.TrimPrefix(s,"Bearer ")}else if c,e:=r.Cookie("mf_token");e==nil{t=c.Value};cl,e:=a.verifier.Verify(t,time.Now().Unix());if e!=nil||cl==nil||cl.Sid==""{return u,"",errors.New("login required")};e=a.db.QueryRow("SELECT u.username,u.name,u.role,u.scope FROM users u JOIN sessions s ON s.username=u.username WHERE u.username=? AND s.sid=? AND s.revoked=0 AND s.expires>? AND u.enabled=1",cl.Sub,cl.Sid,time.Now().Unix()).Scan(&u.Username,&u.Name,&u.Role,&u.Scope);if e!=nil||u.Role!=cl.Role{return u,"",errors.New("login required")};return u,cl.Sid,nil}
func (a *App) can(u User,p string)bool{return a.verifier.RBACAllowed(u.Role,p)}
func allScope(u User)bool{return u.Role=="admin"||u.Role=="plant_director"||u.Role=="deputy"}
func scopeArgs(u User)(string,string){if allScope(u){return "1",""};return "0",u.Scope}
const scopeSQL="(?='1' OR instr(','||?||',',','||p.department||',')>0)"
func (a *App) serve(w http.ResponseWriter,r *http.Request){
 iam.AttachSecurityHeaders(w)
 w.Header().Set("Content-Security-Policy","default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
 host,_,e:=net.SplitHostPort(r.RemoteAddr);ip,ie:=netip.ParseAddr(host);ok:=false;if e==nil&&ie==nil{for _,p:=range a.nets{if p.Contains(ip.Unmap()){ok=true;break}}};if !ok{fail(w,403,"IP not allowed");return}
 path:=r.URL.Path;m:=r.Method
 if m=="GET"&&path=="/static/ui.css"{w.Header().Set("Content-Type","text/css; charset=utf-8");w.Write(uiCSS);return}
 if m=="GET"&&path=="/static/ui.js"{w.Header().Set("Content-Type","text/javascript; charset=utf-8");w.Write(uiJS);return}
 if path=="/"&&m=="GET"{w.Header().Set("Content-Type","text/html; charset=utf-8");w.Write(workspace);return}
 if path=="/legacy"&&m=="GET"{w.Header().Set("Content-Type","text/html; charset=utf-8");w.Write(page);return}
 if path=="/health"&&m=="GET"{out(w,map[string]any{"status":"ok","version":"0.4.0"});return}
 if path=="/auth/login"&&m=="POST"{if !a.verifier.CSRFAllowed(m,true,r.Header.Get("Origin")){fail(w,403,"origin not allowed");return};var v struct{Username,Password string};if !read(w,r,&v){return};var u User;var hash string
 e:=a.db.QueryRow("SELECT username,name,role,scope,password_hash FROM users WHERE username=? AND enabled=1",v.Username).Scan(&u.Username,&u.Name,&u.Role,&u.Scope,&hash);if e!=nil||bcrypt.CompareHashAndPassword([]byte(hash),[]byte(v.Password))!=nil{a.audit(v.Username,"login-denied","auth","");fail(w,401,"invalid credentials");return};sid:=random(24);exp:=time.Now().Add(15*time.Minute).Unix();if _,e=a.db.Exec("INSERT INTO sessions VALUES(?,?,?,0)",sid,u.Username,exp);e!=nil{fail(w,500,"session error");return}
 http.SetCookie(w,&http.Cookie{Name:"mf_token",Value:a.token(u,sid,exp),Path:"/",HttpOnly:true,Secure:r.TLS!=nil,SameSite:http.SameSiteLaxMode,MaxAge:900});a.audit(u.Username,"login","auth","");out(w,u);return}
 u,sid,e:=a.auth(r);if e!=nil{fail(w,401,"login required");return}
 if !a.verifier.CSRFAllowed(m,r.Header.Get("Cookie")!="",r.Header.Get("Origin")){fail(w,403,"origin not allowed");return}
 if path=="/auth/logout"&&m=="POST"{a.db.Exec("UPDATE sessions SET revoked=1 WHERE sid=?",sid);http.SetCookie(w,&http.Cookie{Name:"mf_token",Path:"/",MaxAge:-1,HttpOnly:true,Secure:r.TLS!=nil});out(w,map[string]bool{"ok":true});return}
 if path=="/auth/password"&&m=="POST"{var v struct{Old,New string};if !read(w,r,&v){return};var old string;a.db.QueryRow("SELECT password_hash FROM users WHERE username=?",u.Username).Scan(&old);if len(v.New)<12||bcrypt.CompareHashAndPassword([]byte(old),[]byte(v.Old))!=nil{fail(w,400,"old password or minimum 12 characters");return};h,e:=bcrypt.GenerateFromPassword([]byte(v.New),12);if e!=nil{fail(w,400,"invalid password");return};tx,e:=a.db.Begin();if e==nil{_,e=tx.Exec("UPDATE users SET password_hash=? WHERE username=?",string(h),u.Username);if e==nil{_,e=tx.Exec("UPDATE sessions SET revoked=1 WHERE username=?",u.Username)};if e==nil{e=tx.Commit()}else{tx.Rollback()}};if e!=nil{fail(w,500,"password update failed");return};a.audit(u.Username,"password-change","auth","");out(w,map[string]bool{"ok":true});return}
 if path=="/api/me"&&m=="GET"{out(w,u);return}
 if path=="/api/projects"&&m=="GET"&&a.can(u,"project:read"){a.query(w,"SELECT * FROM projects ORDER BY start DESC,id DESC");return}
 if path=="/api/packages"&&m=="GET"&&a.can(u,"job:read"){g,s:=scopeArgs(u);a.query(w,"SELECT p.* FROM packages p WHERE project_id=? AND "+scopeSQL+" ORDER BY id",r.URL.Query().Get("project"),g,s);return}
 if path=="/api/jobs"&&m=="GET"&&a.can(u,"job:read"){g,s:=scopeArgs(u);a.query(w,"SELECT j.*,p.name AS package,p.department FROM jobs j JOIN packages p ON p.id=j.package_id WHERE p.project_id=? AND "+scopeSQL+" ORDER BY p.id,j.id",r.URL.Query().Get("project"),g,s);return}
 if path=="/api/daily"&&m=="GET"&&a.can(u,"job:read"){g,s:=scopeArgs(u);a.query(w,"SELECT d.* FROM daily d JOIN jobs j ON j.id=d.job_id JOIN packages p ON p.id=j.package_id WHERE p.project_id=? AND "+scopeSQL+" ORDER BY day",r.URL.Query().Get("project"),g,s);return}
 if path=="/api/manpower"&&m=="GET"&&a.can(u,"job:read"){g,s:=scopeArgs(u);a.query(w,"SELECT d.day,d.kind,p.department,SUM(CASE WHEN trim(d.raw)!='' AND trim(d.raw) NOT GLOB '*[^0-9.]*' THEN CAST(d.raw AS REAL) ELSE 0 END) AS numeric_total,COUNT(*) AS recorded_cells FROM daily d JOIN jobs j ON j.id=d.job_id JOIN packages p ON p.id=j.package_id WHERE p.project_id=? AND "+scopeSQL+" GROUP BY d.day,d.kind,p.department ORDER BY d.day",r.URL.Query().Get("project"),g,s);return}
 if path=="/api/import"&&m=="POST"&&u.Role=="admin"{var b Bundle;if !read(w,r,&b){return};n,e:=a.importBundle(b,u.Username);if e!=nil{fail(w,400,e.Error());return};out(w,map[string]int{"imported":n});return}
 if path=="/api/clone"&&m=="POST"&&u.Role=="admin"{var v struct{ID int;Title,Start,End string};if !read(w,r,&v){return};id,e:=a.clone(v.ID,v.Title,v.Start,v.End,u.Username);if e!=nil{fail(w,400,e.Error());return};out(w,map[string]int64{"id":id});return}
 if path=="/api/project-state"&&m=="POST"&&a.can(u,"project:approve"){var v struct{ID int;State string};if !read(w,r,&v){return};if v.State!="approved"&&v.State!="closed"&&v.State!="draft"{fail(w,400,"invalid state");return};a.write(w,u,"project-state",strconv.Itoa(v.ID),"UPDATE projects SET state=? WHERE id=?",v.State,v.ID);return}
 if path=="/api/job"&&m=="POST"&&a.can(u,"job:plan"){var v struct{ID,PackageID,Version int;No,Equipment,Content,Contractor,Supervisor,ContractRef,Force string};if !read(w,r,&v){return};if strings.TrimSpace(v.Content)==""||!validForce(v.Force){fail(w,400,"content and valid force required");return};g,s:=scopeArgs(u);if v.ID==0 {a.write(w,u,"job-create",strconv.Itoa(v.PackageID),"INSERT INTO jobs(package_id,no,equipment,content,contractor,supervisor,contract_ref,force) SELECT p.id,?,?,?,?,?,?,? FROM packages p JOIN projects x ON x.id=p.project_id WHERE p.id=? AND x.state='draft' AND "+scopeSQL,v.No,v.Equipment,v.Content,v.Contractor,v.Supervisor,v.ContractRef,v.Force,v.PackageID,g,s)}else{a.write(w,u,"job-edit",strconv.Itoa(v.ID),"UPDATE jobs SET no=?,equipment=?,content=?,contractor=?,supervisor=?,contract_ref=?,force=?,version=version+1 WHERE id=? AND version=? AND package_id IN (SELECT p.id FROM packages p JOIN projects x ON x.id=p.project_id WHERE x.state='draft' AND "+scopeSQL+")",v.No,v.Equipment,v.Content,v.Contractor,v.Supervisor,v.ContractRef,v.Force,v.ID,v.Version,g,s)};return}
 if path=="/api/daily"&&m=="POST"{var v struct{JobID,Version int;Day,Kind,Raw string};if !read(w,r,&v){return};perm:="job:actual";if v.Kind=="plan"{perm="job:plan"}else if v.Kind!="actual"{fail(w,400,"invalid kind");return};if !a.can(u,perm)||!validDate(v.Day){fail(w,403,"invalid date or permission");return};g,s:=scopeArgs(u);tx,e:=a.db.Begin();if e!=nil{fail(w,500,"database busy");return};defer tx.Rollback();q:="UPDATE jobs SET version=version+1 WHERE id=? AND version=? AND package_id IN (SELECT p.id FROM packages p JOIN projects x ON x.id=p.project_id WHERE ? BETWEEN p.start AND p.end AND x.state!='closed' AND (?!='plan' OR x.state='draft') AND "+scopeSQL+")";res,e:=tx.Exec(q,v.JobID,v.Version,v.Day,v.Kind,g,s);if e!=nil{fail(w,500,"update failed");return};n,_:=res.RowsAffected();if n!=1{fail(w,409,"out of scope, frozen plan or stale version");return};if v.Raw==""{_,e=tx.Exec("DELETE FROM daily WHERE job_id=? AND day=? AND kind=?",v.JobID,v.Day,v.Kind)}else{_,e=tx.Exec("INSERT INTO daily VALUES(?,?,?,?) ON CONFLICT(job_id,day,kind) DO UPDATE SET raw=excluded.raw",v.JobID,v.Day,v.Kind,v.Raw)};if e==nil{_,e=tx.Exec("INSERT INTO audit(actor,action,resource,detail) VALUES(?,?,?,?)",u.Username,"daily-"+v.Kind,strconv.Itoa(v.JobID),v.Day+":"+v.Raw)};if e==nil{e=tx.Commit()};if e!=nil{fail(w,500,"daily write failed");return};out(w,map[string]bool{"ok":true});return}
 if path=="/api/progress"&&m=="POST"{var v struct{ID,Version int;Progress *int;Status,Remarks string};if !read(w,r,&v){return};perm:="job:actual";if v.Status=="accepted"{perm="job:accept"};if !a.can(u,perm)||!validStatus(v.Status)||v.Progress!=nil&&(*v.Progress<0||*v.Progress>100)||((v.Status=="completed"||v.Status=="accepted")&&(v.Progress==nil||*v.Progress!=100)){fail(w,403,"invalid progress or permission");return};g,s:=scopeArgs(u);a.write(w,u,"progress",strconv.Itoa(v.ID),"UPDATE jobs SET progress=?,status=?,remarks=?,version=version+1 WHERE id=? AND version=? AND status!='accepted' AND package_id IN(SELECT p.id FROM packages p JOIN projects x ON x.id=p.project_id WHERE x.state!='closed' AND "+scopeSQL+")",v.Progress,v.Status,v.Remarks,v.ID,v.Version,g,s);return}
 if path=="/api/contractors"&&m=="GET"&&a.can(u,"contract:read"){a.query(w,"SELECT * FROM contractors ORDER BY name");return}
 if path=="/api/contracts"&&m=="GET"&&a.can(u,"contract:read"){a.query(w,"SELECT c.*,k.name AS contractor FROM contracts c JOIN contractors k ON k.id=c.contractor_id ORDER BY c.ref");return}
 if path=="/api/contractors"&&m=="POST"&&u.Role=="admin"{var v struct{Name,Notes string};if !read(w,r,&v){return};if strings.TrimSpace(v.Name)==""{fail(w,400,"name required");return};a.write(w,u,"contractor",v.Name,"INSERT INTO contractors(name,notes) VALUES(?,?)",v.Name,v.Notes);return}
 if path=="/api/contracts"&&m=="POST"&&u.Role=="admin"{var v struct{ContractorID int;Ref,Description string};if !read(w,r,&v){return};if strings.TrimSpace(v.Ref)==""{fail(w,400,"reference required");return};a.write(w,u,"contract",v.Ref,"INSERT INTO contracts(contractor_id,ref,description) VALUES(?,?,?)",v.ContractorID,v.Ref,v.Description);return}
 if path=="/api/users"&&m=="GET"&&u.Role=="admin"{a.query(w,"SELECT username,name,role,scope,enabled FROM users ORDER BY username");return}
 if path=="/api/users"&&m=="POST"&&u.Role=="admin"{var v struct{Username,Name,Role,Scope,Password string};if !read(w,r,&v){return};_,ok:=policy[v.Role];if !ok||v.Username==""||len(v.Password)<12||v.Username=="admin"||((v.Role=="manager"||v.Role=="supervisor"||v.Role=="staff")&&strings.TrimSpace(v.Scope)==""){fail(w,400,"invalid account, role, scope or password");return};h,e:=bcrypt.GenerateFromPassword([]byte(v.Password),12);if e!=nil{fail(w,400,"invalid password");return};a.write(w,u,"user-create",v.Username,"INSERT INTO users(username,name,role,scope,password_hash) VALUES(?,?,?,?,?)",v.Username,v.Name,v.Role,v.Scope,string(h));return}
 if path=="/api/users/disable"&&m=="POST"&&u.Role=="admin"{var v struct{Username string};if !read(w,r,&v){return};if v.Username=="admin"{fail(w,400,"bootstrap admin cannot be disabled");return};a.write(w,u,"user-disable",v.Username,"UPDATE users SET enabled=0 WHERE username=?",v.Username);return}
 if path=="/api/audit"&&m=="GET"&&u.Role=="admin"{a.query(w,"SELECT * FROM audit ORDER BY id DESC LIMIT 2000");return}
 if path=="/api/status"&&m=="GET"&&u.Role=="admin"{out(w,map[string]any{"version":"0.4.0","uptime_seconds":int(time.Since(a.started).Seconds()),"database":a.cfg.Database});return}
 if a.nativeProject(w,r,u){return}
 if a.workbookRoute(w,r,u){return}
 if a.planner(w,r,u){return}
 a.audit(u.Username,"denied",path,m);fail(w,403,"permission denied or unknown endpoint")
}
func (a *App) query(w http.ResponseWriter,q string,args ...any){rows,e:=a.db.Query(q,args...);if e!=nil{fail(w,500,"query failed");return};defer rows.Close();cols,_:=rows.Columns();result:=[]map[string]any{};for rows.Next(){v:=make([]any,len(cols));ptr:=make([]any,len(cols));for i:=range v{ptr[i]=&v[i]};if rows.Scan(ptr...)!=nil{fail(w,500,"scan failed");return};m:=map[string]any{};for i,k:=range cols{if b,ok:=v[i].([]byte);ok{m[k]=string(b)}else{m[k]=v[i]}};result=append(result,m)};if rows.Err()!=nil{fail(w,500,"query incomplete");return};out(w,result)}
func (a *App) write(w http.ResponseWriter,u User,act,res,q string,args ...any){tx,e:=a.db.Begin();if e!=nil{fail(w,500,"database busy");return};defer tx.Rollback();r,e:=tx.Exec(q,args...);if e!=nil{fail(w,400,"write rejected");return};n,_:=r.RowsAffected();if n!=1{fail(w,409,"not found, no permission, frozen plan or stale version");return};_,e=tx.Exec("INSERT INTO audit(actor,action,resource,detail) VALUES(?,?,?,?)",u.Username,act,res,"");if e==nil{e=tx.Commit()};if e!=nil{fail(w,500,"commit failed");return};out(w,map[string]bool{"ok":true})}
func validDate(s string)bool{_,e:=time.Parse("2006-01-02",s);return e==nil}
func validForce(s string)bool{return s=="unknown"||s=="internal"||s=="contractor"||s=="mixed"}
func validStatus(s string)bool{switch s{case "unreported","not_started","in_progress","blocked","completed","accepted":return true};return false}
func (a *App) importBundle(b Bundle,actor string)(int,error){
 if len(b.Projects)==0||len(b.Projects)>50{return 0,errors.New("expected 1–50 projects")};tx,e:=a.db.Begin();if e!=nil{return 0,e};defer tx.Rollback();n:=0
 for _,p:=range b.Projects{if p.Title==""||p.SourceHash==""||!validDate(p.Start)||!validDate(p.End)||p.Start>p.End{return 0,errors.New("invalid project metadata")}
 r,e:=tx.Exec("INSERT INTO projects(title,source,source_hash,start,end,revision) VALUES(?,?,?,?,?,?) ON CONFLICT(source_hash) DO NOTHING",p.Title,p.Source,p.SourceHash,p.Start,p.End,p.Revision);if e!=nil{return 0,e};cnt,_:=r.RowsAffected();if cnt==0{continue};id,_:=r.LastInsertId()
 for _,k:=range p.Packages{if k.Name==""||k.Department==""||!validDate(k.Start)||!validDate(k.End)||k.Start>k.End{return 0,errors.New("invalid package")};r,e:=tx.Exec("INSERT INTO packages(project_id,name,department,capacity,start,end,metadata) VALUES(?,?,?,?,?,?,?)",id,k.Name,k.Department,k.Capacity,k.Start,k.End,k.Metadata);if e!=nil{return 0,e};pid,_:=r.LastInsertId();for _,j:=range k.Jobs{if strings.TrimSpace(j.Content)==""{continue};if !validForce(j.Force){j.Force="unknown"};r,e:=tx.Exec("INSERT INTO jobs(package_id,source_row,no,equipment,content,contractor,supervisor,force) VALUES(?,?,?,?,?,?,?,?)",pid,j.SourceRow,j.No,j.Equipment,j.Content,j.Contractor,j.Supervisor,j.Force);if e!=nil{return 0,e};jid,_:=r.LastInsertId();for _,d:=range j.Cells{if !validDate(d.Day)||d.Day<k.Start||d.Day>k.End||(d.Kind!="plan"&&d.Kind!="actual"){return 0,errors.New("invalid daily cell")};if d.Raw!=""{if _,e=tx.Exec("INSERT INTO daily VALUES(?,?,?,?)",jid,d.Day,d.Kind,d.Raw);e!=nil{return 0,e}}}}}
 if _,e=tx.Exec("INSERT INTO audit(actor,action,resource,detail) VALUES(?,?,?,?)",actor,"import",strconv.FormatInt(id,10),p.SourceHash);e!=nil{return 0,e};n++};return n,tx.Commit()
}
func (a *App) clone(old int,title,start,end,actor string)(int64,error){
 if title==""||!validDate(start)||!validDate(end)||start>end{return 0,errors.New("invalid clone dates")};tx,e:=a.db.Begin();if e!=nil{return 0,e};defer tx.Rollback();var oldStart string;if e=tx.QueryRow("SELECT start FROM projects WHERE id=?",old).Scan(&oldStart);e!=nil{return 0,e};t1,_:=time.Parse("2006-01-02",oldStart);t2,_:=time.Parse("2006-01-02",start);shift:=int(t2.Sub(t1).Hours()/24);offset:=fmt.Sprintf("%+d days",shift);r,e:=tx.Exec("INSERT INTO projects(title,source,start,end,revision,parent_id) VALUES(?,'cloned',?,?,'new',?)",title,start,end,old);if e!=nil{return 0,e};id,_:=r.LastInsertId()
 // Copy package scope and job definitions, not actuals, progress or contract commitments.
 if _,e=tx.Exec("INSERT INTO packages(project_id,name,department,capacity,start,end,metadata) SELECT ?,name,department,capacity,date(start,?),date(end,?),metadata FROM packages WHERE project_id=?",id,offset,offset,old);e!=nil{return 0,e}
 if _,e=tx.Exec("UPDATE packages SET end=max(end,?) WHERE project_id=?",end,id);e!=nil{return 0,e}
 if _,e=tx.Exec("INSERT INTO jobs(package_id,source_row,no,equipment,content,contractor,supervisor,force) SELECT np.id,j.id,j.no,j.equipment,j.content,j.contractor,j.supervisor,j.force FROM jobs j JOIN packages p ON p.id=j.package_id JOIN packages np ON np.name=p.name AND np.project_id=? WHERE p.project_id=?",id,old);e!=nil{return 0,e}
 if _,e=tx.Exec("INSERT INTO daily SELECT nj.id,date(d.day,?),d.kind,d.raw FROM daily d JOIN jobs nj ON nj.source_row=d.job_id JOIN packages p ON p.id=nj.package_id WHERE p.project_id=? AND d.kind='plan' AND date(d.day,?) BETWEEN p.start AND p.end",offset,id,offset);e!=nil{return 0,e}
 if _,e=tx.Exec("INSERT INTO project_calendar SELECT ?,shifts FROM project_calendar WHERE project_id=?",id,old);e!=nil{return 0,e}
 if _,e=tx.Exec("INSERT INTO job_schedule SELECT nj.id,date(z.start,?),z.hours FROM job_schedule z JOIN jobs nj ON nj.source_row=z.job_id JOIN packages p ON p.id=nj.package_id WHERE p.project_id=?",offset,id);e!=nil{return 0,e}
 if _,e=tx.Exec("INSERT INTO dependencies SELECT a.id,b.id,d.lag FROM dependencies d JOIN jobs a ON a.source_row=d.predecessor JOIN jobs b ON b.source_row=d.successor JOIN packages p ON p.id=a.package_id JOIN packages q ON q.id=b.package_id WHERE p.project_id=? AND q.project_id=?",id,id);e!=nil{return 0,e}
 if _,e=tx.Exec("INSERT INTO job_steps(job_id,seq,title,hours) SELECT nj.id,z.seq,z.title,z.hours FROM job_steps z JOIN jobs nj ON nj.source_row=z.job_id JOIN packages p ON p.id=nj.package_id WHERE p.project_id=?",id);e!=nil{return 0,e}
 if _,e=tx.Exec("INSERT INTO audit(actor,action,resource,detail) VALUES(?,?,?,?)",actor,"clone",strconv.FormatInt(id,10),strconv.Itoa(old));e!=nil{return 0,e};return id,tx.Commit()
}
