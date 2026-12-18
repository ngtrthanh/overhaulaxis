package main

import (
 "net/http"
 "strings"
 "strconv"
)
func(a *App) nativeProject(w http.ResponseWriter,r *http.Request,u User)bool{
 if r.URL.Path!="/api/project-create"&&r.URL.Path!="/api/package-create"{return false}
 if r.Method!="POST"||u.Role!="admin"{fail(w,403,"admin required");return true}
 var v struct{Title,Start,End,Department,Name string;ProjectID int}
 if !read(w,r,&v){return true}
 tx,e:=a.db.Begin();if e!=nil{fail(w,500,"database busy");return true};defer tx.Rollback()
 reject:=func(s string)bool{fail(w,400,s);return true}
 var id int64
 if r.URL.Path=="/api/project-create"{
  if strings.TrimSpace(v.Title)==""||len(v.Title)>250||!validDate(v.Start)||!validDate(v.End)||dayDelta(v.Start,v.End)<0||dayDelta(v.Start,v.End)>34{return reject("title and 1–35 day window required")}
  res,e:=tx.Exec("INSERT INTO projects(title,source,start,end,revision) VALUES(?,'native',?,?,'new')",strings.TrimSpace(v.Title),v.Start,v.End);if e!=nil{return reject("project creation failed")};id,e=res.LastInsertId();if e!=nil{return reject("project creation failed")}
  for _,d:=range []struct{code,name string}{{"RM","Raw Mill"},{"KILN","Kiln"},{"MEC","Mechanical"},{"ELEC","Electrical"},{"WHPG","WHPG"}}{
   if _,e=tx.Exec("INSERT INTO packages(project_id,name,department,start,end) VALUES(?,?,?,?,?)",id,d.name,d.code,v.Start,v.End);e!=nil{return reject("default package creation failed")}
  }
 }else{
  d:=strings.ToUpper(strings.TrimSpace(v.Department));if d==""||len(d)>32||strings.ContainsAny(d,",|")||strings.TrimSpace(v.Name)==""||len(v.Name)>120{return reject("valid department code and package name required")}
  var st,en,state string;if e=tx.QueryRow("SELECT start,end,state FROM projects WHERE id=?",v.ProjectID).Scan(&st,&en,&state);e!=nil||state!="draft"{return reject("draft project required")}
  res,e:=tx.Exec("INSERT INTO packages(project_id,name,department,start,end) VALUES(?,?,?,?,?)",v.ProjectID,strings.TrimSpace(v.Name),d,st,en);if e!=nil{return reject("package name already exists or invalid project")};id,e=res.LastInsertId();if e!=nil{return reject("package creation failed")}
 }
 if _,e=tx.Exec("INSERT INTO audit(actor,action,resource,detail) VALUES(?,?,?,?)",u.Username,r.URL.Path,strconv.FormatInt(id,10),"native planning");e!=nil{return reject("audit failed")}
 if e=tx.Commit();e!=nil{return reject("commit failed")};out(w,map[string]int64{"id":id});return true
}
