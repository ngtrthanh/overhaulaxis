package main

import (
 "crypto/ed25519"
 "crypto/rand"
 "database/sql"
 "encoding/base64"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "overhaulaxis/internal/iam"
 _ "modernc.org/sqlite"
)
func TestNativeProjectAndAtomicTaskPlan(t *testing.T) {
 db,e:=sql.Open("sqlite",":memory:");if e!=nil{t.Fatal(e)};defer db.Close();db.SetMaxOpenConns(1)
 if _,e=db.Exec(schema);e!=nil{t.Fatal(e)}
 pub,_,e:=ed25519.GenerateKey(rand.Reader);if e!=nil{t.Fatal(e)}
 verifier,e:=iam.NewVerifier(base64.RawURLEncoding.EncodeToString(pub),nil,policy,nil);if e!=nil{t.Fatal(e)}
 a:=&App{db:db,verifier:verifier}
 admin:=User{Username:"admin",Role:"admin"}
 post:=func(path,body string,u User) *httptest.ResponseRecorder{r:=httptest.NewRequest(http.MethodPost,path,strings.NewReader(body));w:=httptest.NewRecorder();if strings.HasPrefix(path,"/api/planner/"){a.planner(w,r,u)}else{a.nativeProject(w,r,u)};return w}
 w:=post("/api/project-create",`{"Title":"Shutdown","Start":"2027-01-01","End":"2027-02-04"}`,admin);if w.Code!=200{t.Fatal(w.Body.String())}
 var created map[string]int64;if e=json.Unmarshal(w.Body.Bytes(),&created);e!=nil{t.Fatal(e)};id:=created["id"]
 var rm,mec int64;if e=db.QueryRow("SELECT id FROM packages WHERE project_id=? AND department='RM'",id).Scan(&rm);e!=nil{t.Fatal(e)};if e=db.QueryRow("SELECT id FROM packages WHERE project_id=? AND department='MEC'",id).Scan(&mec);e!=nil{t.Fatal(e)}
 for _,p:=range []int64{rm,mec,rm}{if _,e=db.Exec("INSERT INTO jobs(package_id,content) VALUES(?,'Test job')",p);e!=nil{t.Fatal(e)}}
 w=post("/api/planner/task-plan",`{"JobID":1,"Version":1,"Start":"2027-01-01","Hours":24,"Predecessors":[]}`,admin);if w.Code!=200{t.Fatal(w.Body.String())}
 w=post("/api/planner/task-plan",`{"JobID":2,"Version":1,"Start":"2027-01-01","Hours":24,"Predecessors":[{"ID":1,"Lag":8}]}`,admin);if w.Code!=200{t.Fatal(w.Body.String())}
 w=post("/api/planner/task-plan",`{"JobID":1,"Version":2,"Start":"2027-01-01","Hours":48,"Predecessors":[{"ID":2,"Lag":0}]}`,admin);if w.Code!=400{t.Fatalf("cycle: %d %s",w.Code,w.Body.String())}
 var h float64;if e=db.QueryRow("SELECT hours FROM job_schedule WHERE job_id=1").Scan(&h);e!=nil||h!=24{t.Fatalf("failed write changed duration: %v %v",h,e)}
 if _,e=db.Exec("INSERT INTO dependencies(predecessor,successor,lag) VALUES(2,3,0)");e!=nil{t.Fatal(e)}
 manager:=User{Username:"manager",Role:"manager",Scope:"RM"}
 w=post("/api/planner/task-plan",`{"JobID":3,"Version":1,"Start":"2027-01-02","Hours":8,"Predecessors":[{"ID":1,"Lag":0}]}`,manager);if w.Code!=200{t.Fatal(w.Body.String())}
 var n int;if e=db.QueryRow("SELECT count(*) FROM dependencies WHERE successor=3").Scan(&n);e!=nil||n!=2{t.Fatalf("hidden link not preserved: %d %v",n,e)}
 w=post("/api/planner/task-plan",`{"JobID":3,"Version":1,"Start":"2027-01-02","Hours":12,"Predecessors":[]}`,manager);if w.Code!=409{t.Fatalf("stale write: %d",w.Code)}
}
