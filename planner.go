package main
import (
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "net/http"
 "strconv"
 "strings"
 "time"
)
type Shift struct {Code string; Hours float64}
var defaultShifts=[]Shift{{"C",8},{"A",8},{"B",8}}
func getShifts(tx *sql.Tx,project int)([]Shift,error){
 var raw string
 e:=tx.QueryRow("SELECT shifts FROM project_calendar WHERE project_id=?",project).Scan(&raw)
 if e==sql.ErrNoRows{return defaultShifts,nil};if e!=nil{return nil,e}
 var s []Shift;e=json.Unmarshal([]byte(raw),&s);return s,e
}
func validateShifts(s []Shift)bool{
 if len(s)<1||len(s)>6{return false};total:=0.0;seen:=map[string]bool{}
 for _,v:=range s{if v.Code==""||len(v.Code)>12||strings.ContainsAny(v.Code,"|,")||seen[v.Code]||v.Hours<=0||v.Hours>24{return false};seen[v.Code]=true;total+=v.Hours}
 return total<=24
}
func shiftValid(s []Shift,code string)bool{for _,v:=range s{if v.Code==code{return true}};return false}
func dayDelta(a,b string)int{t,_:=time.Parse("2006-01-02",a);u,_:=time.Parse("2006-01-02",b);return int(u.Sub(t).Hours()/24)}
func(a *App)planner(w http.ResponseWriter,r *http.Request,u User)bool{
 path,m:=r.URL.Path,r.Method
 if !strings.HasPrefix(path,"/api/planner/"){return false}
 key:=strings.TrimPrefix(path,"/api/planner/")
 g,s:=scopeArgs(u);project:=r.URL.Query().Get("project")
 if m=="GET"&&a.can(u,"job:read"){
  switch key{
  case "calendar":a.query(w,"SELECT * FROM project_calendar WHERE project_id=?",project);return true
  case "schedule":a.query(w,"SELECT z.* FROM job_schedule z JOIN jobs j ON j.id=z.job_id JOIN packages p ON p.id=j.package_id WHERE p.project_id=? AND "+scopeSQL,project,g,s);return true
  case "dependencies":a.query(w,"SELECT d.* FROM dependencies d JOIN jobs j ON j.id=d.successor JOIN packages p ON p.id=j.package_id JOIN jobs k ON k.id=d.predecessor JOIN packages q ON q.id=k.package_id WHERE p.project_id=? AND q.project_id=p.project_id AND "+scopeSQL+" AND (?='1' OR instr(','||?||',',','||q.department||',')>0)",project,g,s,g,s);return true
  case "steps":a.query(w,"SELECT z.* FROM job_steps z JOIN jobs j ON j.id=z.job_id JOIN packages p ON p.id=j.package_id WHERE p.project_id=? AND "+scopeSQL+" ORDER BY z.seq",project,g,s);return true
  case "allocation":a.query(w,"SELECT z.* FROM shift_alloc z JOIN jobs j ON j.id=z.job_id JOIN packages p ON p.id=j.package_id WHERE p.project_id=? AND "+scopeSQL,project,g,s);return true
  case "capacity":a.query(w,"SELECT c.* FROM shift_capacity c WHERE c.project_id=? AND (?='1' OR instr(','||?||',',','||c.department||',')>0)",project,g,s);return true
  case "reports":a.query(w,"SELECT z.*,j.content,j.equipment,p.department FROM shift_reports z JOIN jobs j ON j.id=z.job_id JOIN packages p ON p.id=j.package_id WHERE p.project_id=? AND "+scopeSQL+" ORDER BY z.day DESC,z.id DESC",project,g,s);return true
  }
 }
 if m!="POST"{fail(w,403,"permission denied");return true}
 var v struct{Predecessors []struct{ID int;Lag float64}; ProjectID,JobID,Version,Predecessor,StepID,Seq,Internal,External int; Start,End,Day,Shift,Department,Title,Status,Remarks string; Hours,Lag float64; Progress *int; Remove bool; Shifts []Shift}
 if !read(w,r,&v){return true}
 perm:="job:plan";if key=="reports"{perm="job:actual";if v.Status=="accepted"{perm="job:accept"}}
 if !a.can(u,perm){fail(w,403,"permission denied");return true}
 tx,e:=a.db.Begin();if e!=nil{fail(w,500,"database busy");return true};defer tx.Rollback()
 reject:=func(msg string)bool{fail(w,400,msg);return true}
 var start,end,state string;var pid int
 if key=="calendar"||key=="capacity"||key=="window"{
  pid=v.ProjectID
  if e=tx.QueryRow("SELECT start,end,state FROM projects WHERE id=?",pid).Scan(&start,&end,&state);e!=nil{return reject("unknown project")}
  if key=="calendar"||key=="window"{
   if u.Role!="admin"||state!="draft"{return reject("admin and draft project required")}
   if key=="calendar"{
    if !validateShifts(v.Shifts){return reject("invalid shifts; total must be 24h or less")}
    var n int;e=tx.QueryRow("SELECT (SELECT count(*) FROM shift_alloc z JOIN jobs j ON j.id=z.job_id JOIN packages p ON p.id=j.package_id WHERE p.project_id=?)+(SELECT count(*) FROM shift_reports z JOIN jobs j ON j.id=z.job_id JOIN packages p ON p.id=j.package_id WHERE p.project_id=?)+(SELECT count(*) FROM shift_capacity WHERE project_id=?)",pid,pid,pid).Scan(&n)
    if e!=nil||n>0{return reject("calendar locked after shift records exist; clone for a new calendar")}
    b,_:=json.Marshal(v.Shifts);_,e=tx.Exec("INSERT INTO project_calendar VALUES(?,?) ON CONFLICT(project_id) DO UPDATE SET shifts=excluded.shifts",pid,string(b))
   }else{
    if !validDate(v.Start)||!validDate(v.End)||dayDelta(v.Start,v.End)<0||dayDelta(v.Start,v.End)>34{return reject("planning window must be 1–35 calendar days")}
    var n int;e=tx.QueryRow("SELECT count(*) FROM jobs j JOIN packages p ON p.id=j.package_id WHERE p.project_id=? AND (EXISTS(SELECT 1 FROM daily d WHERE d.job_id=j.id AND d.day NOT BETWEEN ? AND ?) OR EXISTS(SELECT 1 FROM shift_reports r WHERE r.job_id=j.id AND r.day NOT BETWEEN ? AND ?) OR EXISTS(SELECT 1 FROM shift_alloc a WHERE a.job_id=j.id AND a.day NOT BETWEEN ? AND ?) OR EXISTS(SELECT 1 FROM job_schedule z WHERE z.job_id=j.id AND z.start NOT BETWEEN ? AND ?))",pid,v.Start,v.End,v.Start,v.End,v.Start,v.End,v.Start,v.End).Scan(&n)
    if e!=nil||n>0{return reject("window would exclude existing records")}
    e=tx.QueryRow("SELECT count(*) FROM shift_capacity WHERE project_id=? AND day NOT BETWEEN ? AND ?",pid,v.Start,v.End).Scan(&n);if e!=nil||n>0{return reject("window would exclude capacity")}
    _,e=tx.Exec("UPDATE projects SET start=?,end=? WHERE id=?",v.Start,v.End,pid);if e==nil{_,e=tx.Exec("UPDATE packages SET start=?,end=? WHERE project_id=?",v.Start,v.End,pid)}
   }
  }else{
   if state=="closed"||!validDate(v.Day)||v.Day<start||v.Day>end||!counts(v.Internal,v.External){return reject("invalid capacity date or count")}
   shifts,se:=getShifts(tx,pid);if se!=nil||!shiftValid(shifts,v.Shift){return reject("invalid shift")}
   var n int;e=tx.QueryRow("SELECT count(*) FROM packages p WHERE p.project_id=? AND p.department=? AND "+scopeSQL,pid,v.Department,g,s).Scan(&n);if e!=nil||n==0{return reject("department outside scope")}
   _,e=tx.Exec("INSERT INTO shift_capacity VALUES(?,?,?,?,?,?) ON CONFLICT(project_id,department,day,shift) DO UPDATE SET internal=excluded.internal,external=excluded.external",pid,v.Department,v.Day,v.Shift,v.Internal,v.External)
  }
 }else{
  var version int;var status string
  e=tx.QueryRow("SELECT p.project_id,p.start,p.end,x.state,j.version,j.status FROM jobs j JOIN packages p ON p.id=j.package_id JOIN projects x ON x.id=p.project_id WHERE j.id=? AND "+scopeSQL,v.JobID,g,s).Scan(&pid,&start,&end,&state,&version,&status)
  if e!=nil||v.Version!=version||state=="closed"||status=="accepted"{fail(w,409,"out of scope, stale version or locked job");return true}
  if key!="reports"&&state!="draft"{return reject("plan frozen; project must be draft")}
  switch key{
  case "task-plan":
   if !validDate(v.Start)||v.Start<start||v.Start>end||v.Hours<=0||v.Hours>840||len(v.Predecessors)>100{return reject("invalid task plan")}
   seen:=map[int]bool{}
   for _,pred:=range v.Predecessors{
    if pred.ID==v.JobID||pred.ID<1||pred.Lag<0||pred.Lag>840||seen[pred.ID]{return reject("invalid or duplicate predecessor")}
    seen[pred.ID]=true
    var n int;e=tx.QueryRow("SELECT count(*) FROM jobs j JOIN packages p ON p.id=j.package_id WHERE j.id=? AND p.project_id=? AND "+scopeSQL,pred.ID,pid,g,s).Scan(&n);if e!=nil||n!=1{return reject("predecessor outside project or scope")}
    e=tx.QueryRow("WITH RECURSIVE reachable(id) AS(SELECT successor FROM dependencies WHERE predecessor=? UNION SELECT d.successor FROM dependencies d JOIN reachable r ON d.predecessor=r.id) SELECT count(*) FROM reachable WHERE id=?",v.JobID,pred.ID).Scan(&n);if e!=nil||n>0{return reject("dependency cycle")}
   }
   // Replace only links visible to this user. Cross-department links outside scope remain untouched.
   _,e=tx.Exec("DELETE FROM dependencies WHERE successor=? AND predecessor IN (SELECT j.id FROM jobs j JOIN packages p ON p.id=j.package_id WHERE p.project_id=? AND "+scopeSQL+")",v.JobID,pid,g,s)
   if e==nil{for _,pred:=range v.Predecessors{_,e=tx.Exec("INSERT INTO dependencies(predecessor,successor,lag) VALUES(?,?,?)",pred.ID,v.JobID,pred.Lag);if e!=nil{break}}}
   if e==nil{_,e=tx.Exec("INSERT INTO job_schedule VALUES(?,?,?) ON CONFLICT(job_id) DO UPDATE SET start=excluded.start,hours=excluded.hours",v.JobID,v.Start,v.Hours)}
  case "schedule":
   if !validDate(v.Start)||v.Start<start||v.Start>end||v.Hours<=0||v.Hours>840{return reject("invalid planned start or duration")}
   _,e=tx.Exec("INSERT INTO job_schedule VALUES(?,?,?) ON CONFLICT(job_id) DO UPDATE SET start=excluded.start,hours=excluded.hours",v.JobID,v.Start,v.Hours)
  case "dependencies":
   if v.Predecessor==v.JobID||v.Lag<0||v.Lag>840{return reject("invalid link")}
   var n int;e=tx.QueryRow("SELECT count(*) FROM jobs j JOIN packages p ON p.id=j.package_id WHERE j.id=? AND p.project_id=? AND "+scopeSQL,v.Predecessor,pid,g,s).Scan(&n);if e!=nil||n!=1{return reject("predecessor outside project or scope")}
   if v.Remove{_,e=tx.Exec("DELETE FROM dependencies WHERE predecessor=? AND successor=?",v.Predecessor,v.JobID)}else{
    e=tx.QueryRow("WITH RECURSIVE reachable(id) AS(SELECT successor FROM dependencies WHERE predecessor=? UNION SELECT d.successor FROM dependencies d JOIN reachable r ON d.predecessor=r.id) SELECT count(*) FROM reachable WHERE id=?",v.JobID,v.Predecessor).Scan(&n);if e!=nil||n>0{return reject("dependency cycle")}
    _,e=tx.Exec("INSERT INTO dependencies VALUES(?,?,?) ON CONFLICT(predecessor,successor) DO UPDATE SET lag=excluded.lag",v.Predecessor,v.JobID,v.Lag)
   }
  case "steps":
   if strings.TrimSpace(v.Title)==""||v.Seq<1||v.Hours<=0||v.Hours>840{return reject("step title, sequence and duration required")}
   _,e=tx.Exec("INSERT INTO job_steps(job_id,seq,title,hours) VALUES(?,?,?,?) ON CONFLICT(job_id,seq) DO UPDATE SET title=excluded.title,hours=excluded.hours",v.JobID,v.Seq,v.Title,v.Hours)
  case "allocation","reports":
   shifts,se:=getShifts(tx,pid);if se!=nil||!shiftValid(shifts,v.Shift)||!validDate(v.Day)||v.Day<start||v.Day>end||!counts(v.Internal,v.External){return reject("invalid shift, date or workforce")}
   if key=="allocation"{_,e=tx.Exec("INSERT INTO shift_alloc VALUES(?,?,?,?,?) ON CONFLICT(job_id,day,shift) DO UPDATE SET internal=excluded.internal,external=excluded.external",v.JobID,v.Day,v.Shift,v.Internal,v.External)}else{
    if !validStatus(v.Status)||v.Progress!=nil&&(*v.Progress<0||*v.Progress>100)||((v.Status=="completed"||v.Status=="accepted")&&(v.Progress==nil||*v.Progress!=100)){return reject("invalid report status or progress")}
    var step any
    if v.StepID!=0{var n int;e=tx.QueryRow("SELECT count(*) FROM job_steps WHERE id=? AND job_id=?",v.StepID,v.JobID).Scan(&n);if e!=nil||n!=1{return reject("step outside job")};step=v.StepID}
    _,e=tx.Exec("INSERT INTO shift_reports(job_id,step_id,day,shift,progress,status,internal,external,remarks,actor) VALUES(?,?,?,?,?,?,?,?,?,?)",v.JobID,step,v.Day,v.Shift,v.Progress,v.Status,v.Internal,v.External,v.Remarks,u.Username)
    if e==nil&&v.StepID!=0{_,e=tx.Exec("UPDATE job_steps SET status=? WHERE id=?",v.Status,v.StepID)}
    if e==nil&&v.StepID==0{_,e=tx.Exec("UPDATE jobs SET progress=?,status=?,remarks=? WHERE id=?",v.Progress,v.Status,v.Remarks,v.JobID)}
   }
  default:return reject("unknown operation")
  }
  if e==nil{_,e=tx.Exec("UPDATE jobs SET version=version+1 WHERE id=?",v.JobID)}
 }
 if e==nil{_,e=tx.Exec("INSERT INTO audit(actor,action,resource,detail) VALUES(?,?,?,?)",u.Username,"planner-"+key,strconv.Itoa(pid),fmt.Sprintf("job=%d day=%s shift=%s",v.JobID,v.Day,v.Shift))}
 if e==nil{e=tx.Commit()};if e!=nil{fail(w,500,"planner transaction failed");return true};out(w,map[string]bool{"ok":true});return true
}
func counts(a,b int)bool{return a>=0&&b>=0&&a<=100000&&b<=100000}
var _=errors.New
