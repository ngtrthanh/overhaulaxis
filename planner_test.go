package main
import("testing";"database/sql"; _ "modernc.org/sqlite")
func TestNormalizePairedRows(t *testing.T){
 v:=NormalizeRequest{Filename:"demo.xlsx",SourceHash:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",Title:"Test",Start:"2027-01-08",End:"2027-01-09",Sheets:[]SourceSheet{{Name:"RM",Rows:[][]string{{"No","Equipment","Work Content","Kind","8","9"},{"1","RM1","Inspect","Plan","4","2"},{"","","","Actual","3",""},{"2","","","Plan","",""},{"","","","Actual","",""}}}},Mappings:[]Mapping{{Name:"RM",Enabled:true,Department:"RM",FirstRow:"2",No:"A",Equipment:"B",Content:"C",Kind:"D",DateRow:"1",FirstDateCol:"E",LastDateCol:"F",FirstDate:"2027-01-08"}}}
 b,e:=normalizeWorkbook(v);if e!=nil{t.Fatal(e)};p:=b.Projects[0].Packages[0];if len(p.Jobs)!=1||p.Capacity!=2||len(p.Jobs[0].Cells)!=3{t.Fatalf("unexpected normalized data: %+v",p)}
 db,e:=sql.Open("sqlite",":memory:");if e!=nil{t.Fatal(e)};defer db.Close();db.SetMaxOpenConns(1);if _,e=db.Exec(schema);e!=nil{t.Fatal(e)};a:=&App{db:db};if _,e=a.importBundle(b,"test");e!=nil{t.Fatal(e)}
 if _,e=db.Exec(schema);e!=nil{t.Fatal(e)};var n int;if e=db.QueryRow("SELECT count(*) FROM jobs").Scan(&n);e!=nil||n!=1{t.Fatalf("migration changed rows: %d %v",n,e)}
}
func TestShiftValidation(t *testing.T){if !validateShifts(defaultShifts)||!validateShifts([]Shift{{"A",7},{"B",7}})||validateShifts([]Shift{{"A",13},{"B",13}})||validateShifts([]Shift{{"A",8},{"A",8}}){t.Fatal("invalid calendar validation")}}
