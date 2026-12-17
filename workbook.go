package main

import (
 "bytes"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "path/filepath"
 "regexp"
 "strconv"
 "strings"
 "time"
 "github.com/xuri/excelize/v2"
 "github.com/extrame/xls"
)
type Detect struct {
 Department string `json:"department"`
 FirstRow int `json:"first_row"`
 No string `json:"no"`
 Equipment string `json:"equipment"`
 Content string `json:"content"`
 Kind string `json:"kind"`
 Contractor string `json:"contractor"`
 Supervisor string `json:"supervisor"`
 DateRow int `json:"date_row"`
 FirstDateCol string `json:"first_date_col"`
 LastDateCol string `json:"last_date_col"`
 Skip bool `json:"skip"`
}
type SourceSheet struct{Name string `json:"name"`;Rows [][]string `json:"rows"`;Detect Detect `json:"detect"`}
type ImportPreview struct{Filename string `json:"filename"`;SourceHash string `json:"source_hash"`;Sheets []SourceSheet `json:"sheets"`}
type Mapping struct{Name string;Enabled bool;Department,FirstRow,No,Equipment,Content,Kind,Contractor,Supervisor,DateRow,FirstDateCol,LastDateCol,FirstDate string}
type NormalizeRequest struct{Filename string `json:"filename"`;SourceHash string `json:"source_hash"`;Title,Revision,Start,End string;Sheets []SourceSheet;Mappings []Mapping}
func at(r []string,i int)string{if i<0||i>=len(r){return ""};return strings.TrimSpace(r[i])}
func clean(s string)string{return strings.ToLower(strings.Join(strings.Fields(s)," "))}
func col(s string)int{n:=0;s=strings.ToUpper(strings.TrimSpace(s));if s==""{return -1};for _,c:=range s{if c<'A'||c>'Z'{return -1};n=n*26+int(c-'A'+1);if n>256{return -1}};return n-1}
func letter(i int)string{if i<0{return ""};s:="";for n:=i+1;n>0;n=(n-1)/26{s=string(rune('A'+(n-1)%26))+s};return s}
func planKind(s string)string{switch clean(s){case "plan","planned","p","kế hoạch":return "plan";case "actual","act","a","thực tế":return "actual"};return ""}
func deptFor(s string)string{v:=strings.ToUpper(s);switch{case strings.Contains(v,"WHPG")||strings.Contains(v,"WHRS"):return "WHPG";case strings.Contains(v,"KILN"):return "KILN";case strings.Contains(v,"ELEC")||strings.Contains(v,"INST")||strings.Contains(v,"POWER"):return "ELEC";case strings.Contains(v,"MEC")||strings.Contains(v,"TENDER")||strings.Contains(v,"REPAIR"):return "MEC";case strings.Contains(v,"RAW")||strings.Contains(v,"RM"):return "RM"};return ""}
func looksDate(s string)bool{if _,e:=time.Parse("2006-01-02",s);e==nil{return true};if n,e:=strconv.ParseFloat(s,64);e==nil{return n==float64(int(n))&&(n>=1&&n<=31||n>=30000&&n<=65000)};for _,l:=range []string{"2-Jan","2 Jan","Jan-2","1/2/2006","1/2/06","02/01/2006","2-Jan-06","2-Jan-2006","Jan 2","1/2","2.1"}{if _,e:=time.Parse(l,s);e==nil{return true}};return false}
func detect(s SourceSheet)Detect{
 d:=Detect{Department:deptFor(s.Name),Skip:strings.Contains(clean(s.Name),"summary")||strings.Contains(clean(s.Name),"manpower")||strings.Contains(clean(s.Name),"total")}
 first,kind:=-1,-1
 for i,r:=range s.Rows{for j,v:=range r{if planKind(v)=="plan"{first,kind=i,j;break}};if first>=0{break}}
 if first<0{d.Skip=true;return d}
 d.FirstRow=first+1;d.Kind=letter(kind)
 for i:=0;i<first;i++{for j,v:=range s.Rows[i]{t:=clean(v);if j>=kind{if strings.Contains(t,"contractor")||strings.Contains(t,"subcontract"){d.Contractor=letter(j)};if strings.Contains(t,"supervisor")||strings.Contains(t,"responsible"){d.Supervisor=letter(j)};continue};switch{case strings.Contains(t,"equipment")||strings.Contains(t,"equip.")||strings.Contains(t,"m/c code"):d.Equipment=letter(j);case strings.Contains(t,"work content")||strings.Contains(t,"description")||strings.Contains(t,"working content")||strings.Contains(t,"job content")||strings.Contains(t,"work item"):d.Content=letter(j);case t=="no"||t=="no."||t=="stt":d.No=letter(j)}}}
 if d.No==""&&kind>0{d.No="A"};if d.Equipment==""&&kind>1{d.Equipment="B"};if d.Content==""&&kind>2{d.Content="C"}
 best:=0;for i:=0;i<first;i++{r:=s.Rows[i];for j:=kind+1;j<len(r);j++{if !looksDate(at(r,j)){continue};k:=j;for k<len(r)&&looksDate(at(r,k)){k++};if k-j>best&&k-j>=3{best=k-j;d.DateRow=i+1;d.FirstDateCol=letter(j);d.LastDateCol=letter(k-1)};j=k-1}}
 if d.Department==""{d.Skip=true}
 return d
}
func xlsRow(s *xls.WorkSheet,i int)(r []string,err error){
 defer func(){if x:=recover();x!=nil{err=fmt.Errorf("XLS row %d: %v",i+1,x)}}()
 row:=func()(r *xls.Row){defer func(){_ = recover()}();return s.Row(i)}();if row==nil{return nil,nil};n:=row.LastCol();if n>256{return nil,fmt.Errorf("too many columns")};r=make([]string,n);for j:=range r{r[j]=row.Col(j)};return
}
func parseWorkbook(name string,b []byte)(p ImportPreview,err error){
 defer func(){if x:=recover();x!=nil{err=fmt.Errorf("workbook parser failed: %v",x)}}()
 hash:=sha256.Sum256(b);p.Filename=filepath.Base(name);p.SourceHash=hex.EncodeToString(hash[:])
 total:=0
 add:=func(s SourceSheet)error{if len(s.Rows)>10000{return fmt.Errorf("sheet exceeds 10,000 rows")};for _,r:=range s.Rows{if len(r)>256{return fmt.Errorf("sheet exceeds 256 columns")};total+=len(r);if total>500000{return fmt.Errorf("workbook exceeds 500,000 cells")}};s.Detect=detect(s);p.Sheets=append(p.Sheets,s);return nil}
 switch strings.ToLower(filepath.Ext(name)){
 case ".xlsx":
  f,e:=excelize.OpenReader(bytes.NewReader(b),excelize.Options{UnzipSizeLimit:64<<20,UnzipXMLSizeLimit:16<<20});if e!=nil{return p,e};defer f.Close()
  names:=f.GetSheetList();if len(names)>50{return p,fmt.Errorf("too many sheets")};for _,n:=range names{rows,e:=f.GetRows(n);if e!=nil{return p,e};if e=add(SourceSheet{Name:n,Rows:rows});e!=nil{return p,e}}
 case ".xls":
  f,e:=xls.OpenReader(bytes.NewReader(b),"utf-8");if e!=nil||f==nil{return p,fmt.Errorf("cannot parse legacy XLS: %v",e)};if f.NumSheets()>50{return p,fmt.Errorf("too many sheets")}
  for i:=0;i<f.NumSheets();i++{s:=f.GetSheet(i);if s==nil{continue};if int(s.MaxRow)>9999{return p,fmt.Errorf("sheet exceeds row limit")};rows:=make([][]string,int(s.MaxRow)+1);for j:=range rows{r,e:=xlsRow(s,j);if e!=nil{return p,e};rows[j]=r};if e=add(SourceSheet{Name:s.Name,Rows:rows});e!=nil{return p,e}}
 default:return p,fmt.Errorf("select .xls or .xlsx")
 }
 if len(p.Sheets)==0{return p,fmt.Errorf("workbook has no sheets")};return p,nil
}
func parseDateCell(s,anchor string)(string,bool){
 if validDate(s){return s,true}
 if n,e:=strconv.ParseFloat(s,64);e==nil&&n>=30000&&n<=65000{t,e:=excelize.ExcelDateToTime(n,false);if e==nil{return t.Format("2006-01-02"),true}}
 for _,l:=range []string{"2-Jan-2006","2-Jan-06","1/2/2006","1/2/06"}{if t,e:=time.Parse(l,s);e==nil{return t.Format("2006-01-02"),true}}
 return "",false
}
func normalizeWorkbook(v NormalizeRequest)(Bundle,error){
 b:=Bundle{};if !validDate(v.Start)||!validDate(v.End)||v.Start>v.End||strings.TrimSpace(v.Title)==""||!regexp.MustCompile("^[a-f0-9]{64}$").MatchString(v.SourceHash){return b,fmt.Errorf("project title, dates and source hash required")}
 if len(v.Sheets)>50||len(v.Mappings)>50{return b,fmt.Errorf("too many sheets")}
 p:=Project{Title:v.Title,Revision:v.Revision,Source:filepath.Base(v.Filename),SourceHash:v.SourceHash,Start:v.Start,End:v.End}
 sheets:=map[string]SourceSheet{};for _,s:=range v.Sheets{sheets[s.Name]=s}
 for _,m:=range v.Mappings{if !m.Enabled{continue};s,ok:=sheets[m.Name];if !ok{return b,fmt.Errorf("unknown sheet: %s",m.Name)};if len(s.Rows)>10000{return b,fmt.Errorf("too many rows")}
  fr,e:=strconv.Atoi(m.FirstRow);if e!=nil||fr<1||fr>len(s.Rows)||col(m.Content)<0||strings.TrimSpace(m.Department)==""{return b,fmt.Errorf("%s: department, content column and first row required",m.Name)}
  dc1,dc2:=col(m.FirstDateCol),col(m.LastDateCol);dateRow,_:=strconv.Atoi(m.DateRow);days:=map[int]string{}
  if dc1>=0||dc2>=0{if dc1<0||dc2<dc1||dc2-dc1>=62{return b,fmt.Errorf("%s: invalid date columns",m.Name)}
   var anchor time.Time;if m.FirstDate!=""{anchor,e=time.Parse("2006-01-02",m.FirstDate);if e!=nil{return b,fmt.Errorf("%s: invalid first date",m.Name)}}
   if anchor.IsZero()&&(dateRow<1||dateRow>len(s.Rows)){return b,fmt.Errorf("%s: choose first calendar date or valid date header row",m.Name)}
   for j:=dc1;j<=dc2;j++{var date string;if !anchor.IsZero(){date=anchor.AddDate(0,0,j-dc1).Format("2006-01-02")}else{var ok bool;date,ok=parseDateCell(at(s.Rows[dateRow-1],j),v.Start);if !ok{return b,fmt.Errorf("%s: ambiguous date at %s%d; enter exact first calendar date to map consecutive days",m.Name,letter(j),dateRow)}};days[j]=date}
  }
  k:=Package{Name:m.Name,Department:strings.ToUpper(strings.TrimSpace(m.Department)),Start:v.Start,End:v.End};for _,d:=range days{if d<k.Start{k.Start=d};if d>k.End{k.End=d}}
  meta,_:=json.Marshal(map[string]any{"sheet":m.Name,"mapping":m,"date_columns":days});k.Metadata=string(meta)
  var pending *Job
  flush:=func(){if pending!=nil{if strings.TrimSpace(pending.Content)!=""{k.Jobs=append(k.Jobs,*pending)};pending=nil}}
  addCells:=func(j *Job,row []string,kind string){if j==nil{return};for c:=dc1;c>=0&&c<=dc2;c++{if val:=at(row,c);val!=""{j.Cells=append(j.Cells,Cell{Day:days[c],Kind:kind,Raw:val})}}}
  for i:=fr-1;i<len(s.Rows);i++{row:=s.Rows[i];kind:="plan";if col(m.Kind)>=0{kind=planKind(at(row,col(m.Kind)));if kind==""{continue}}
   if kind=="actual"{addCells(pending,row,"actual");continue}
   flush();k.Capacity++;j:=Job{No:at(row,col(m.No)),SourceRow:i+1,Equipment:at(row,col(m.Equipment)),Content:at(row,col(m.Content)),Contractor:at(row,col(m.Contractor)),Supervisor:at(row,col(m.Supervisor)),Force:"unknown"};if j.Content==""{continue};if t:=clean(j.Content);strings.HasPrefix(t,"total manpower")||strings.HasPrefix(t,"subtotal")||t=="total"{continue};pending=&j;addCells(pending,row,"plan")
  };flush();p.Packages=append(p.Packages,k)
 }
 if len(p.Packages)==0{return b,fmt.Errorf("select at least one mapped work package")};b.Projects=[]Project{p};return b,nil
}
func(a *App) workbookRoute(w http.ResponseWriter,r *http.Request,u User)bool{
 if r.URL.Path!="/api/import-preview"&&r.URL.Path!="/api/import-normalize"{return false}
 if r.Method!="POST"||u.Role!="admin"{fail(w,403,"admin only");return true}
 if r.URL.Path=="/api/import-preview"{r.Body=http.MaxBytesReader(w,r.Body,24<<20);if e:=r.ParseMultipartForm(4<<20);e!=nil{fail(w,400,"invalid upload");return true};if r.MultipartForm!=nil{defer r.MultipartForm.RemoveAll()};f,h,e:=r.FormFile("file");if e!=nil{fail(w,400,"file required");return true};defer f.Close();b,e:=io.ReadAll(io.LimitReader(f,20<<20+1));if e!=nil||len(b)>20<<20{fail(w,400,"file exceeds 20 MB");return true};p,e:=parseWorkbook(h.Filename,b);if e!=nil{fail(w,400,e.Error());return true};out(w,p);return true}
 var v NormalizeRequest;if !read(w,r,&v){return true};b,e:=normalizeWorkbook(v);if e!=nil{fail(w,400,e.Error());return true};out(w,b);return true
}
