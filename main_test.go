package main

import (
 "database/sql"
 "testing"
 _ "modernc.org/sqlite"
)

func TestImportCloneAndScope(t *testing.T) {
 db,e:=sql.Open("sqlite",":memory:");if e!=nil{t.Fatal(e)};defer db.Close();db.SetMaxOpenConns(1)
 if _,e=db.Exec(schema);e!=nil{t.Fatal(e)}
 a:=&App{db:db}
 b:=Bundle{Projects:[]Project{{Title:"Test overhaul",SourceHash:"test-hash",Start:"2026-03-04",End:"2026-03-21",Packages:[]Package{{Name:"Raw Mill",Department:"RM",Capacity:3,Start:"2026-03-03",End:"2026-03-22",Jobs:[]Job{{Content:"Test repair",Force:"unknown",Cells:[]Cell{{Day:"2026-03-04",Kind:"plan",Raw:"5"},{Day:"2026-03-05",Kind:"actual",Raw:"6"}}}}}}}}}
 n,e:=a.importBundle(b,"tester");if e!=nil||n!=1{t.Fatalf("import: %d %v",n,e)}
 n,e=a.importBundle(b,"tester");if e!=nil||n!=0{t.Fatalf("duplicate: %d %v",n,e)}
 id,e:=a.clone(1,"New","2027-01-08","2027-01-29","tester");if e!=nil{t.Fatal(e)}
 var count int
 e=db.QueryRow("SELECT count(*) FROM daily d JOIN jobs j ON j.id=d.job_id JOIN packages p ON p.id=j.package_id WHERE p.project_id=? AND d.kind='actual'",id).Scan(&count);if e!=nil||count!=0{t.Fatalf("actual leaked: %d %v",count,e)}
 e=db.QueryRow("SELECT count(*) FROM daily d JOIN jobs j ON j.id=d.job_id JOIN packages p ON p.id=j.package_id WHERE p.project_id=? AND d.kind='plan' AND day='2027-01-08'",id).Scan(&count);if e!=nil||count!=1{t.Fatalf("plan clone: %d %v",count,e)}
 g,s:=scopeArgs(User{Role:"staff",Scope:"ELEC"});e=db.QueryRow("SELECT count(*) FROM packages p WHERE "+scopeSQL,g,s).Scan(&count);if e!=nil||count!=0{t.Fatalf("scope leak: %d %v",count,e)}
}
