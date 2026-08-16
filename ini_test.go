package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `; 全局设置
name = demo

[server]
host = 127.0.0.1
port = 8080   ; 监听端口

[log]
level = debug
file  = /var/log/app.log
`

func parse(t *testing.T, s string) *File {
	t.Helper()
	f, err := Parse(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// render 把文件渲染成字符串，省得每个用例都开一个 buffer。
func render(t *testing.T, f *File) string {
	t.Helper()
	var buf bytes.Buffer
	if err := f.Render(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestGet(t *testing.T) {
	f := parse(t, sample)
	cases := []struct{ sec, key, want string }{
		{"", "name", "demo"},
		{"server", "host", "127.0.0.1"},
		{"server", "port", "8080"},
		{"log", "level", "debug"},
		{"log", "file", "/var/log/app.log"},
	}
	for _, c := range cases {
		got, ok := f.Get(c.sec, c.key)
		if !ok {
			t.Errorf("[%s]%s 没读到", c.sec, c.key)
			continue
		}
		if got != c.want {
			t.Errorf("[%s]%s = %q，想要 %q", c.sec, c.key, got, c.want)
		}
	}
}

// 同名的键出现在不同 section 下，必须各归各的。
// 用正则/sed 改配置最容易在这里翻车。
func TestSameKeyInDifferentSections(t *testing.T) {
	f := parse(t, `
[a]
port = 1

[b]
port = 2
`)
	if v, _ := f.Get("a", "port"); v != "1" {
		t.Errorf("a.port = %q，想要 1", v)
	}
	if v, _ := f.Get("b", "port"); v != "2" {
		t.Errorf("b.port = %q，想要 2", v)
	}
}

func TestGetMissing(t *testing.T) {
	f := parse(t, sample)
	if _, ok := f.Get("server", "没有这个键"); ok {
		t.Error("不存在的键不该返回 ok")
	}
	if _, ok := f.Get("没有这个节", "host"); ok {
		t.Error("不存在的 section 不该返回 ok")
	}
}

// 行尾注释必须被切掉，不能混进值里。
func TestTrailingCommentStripped(t *testing.T) {
	f := parse(t, "[s]\nport = 8080   ; 监听端口\nname = x  # 说明\n")
	if v, _ := f.Get("s", "port"); v != "8080" {
		t.Errorf("port = %q，行尾注释没切掉", v)
	}
	// 注意：# 刻意不当行内注释切掉，否则 "color = #FF0000" 这种颜色值会被误伤。
	// 所以 name 的值里仍带着 # 说明，这是有意的设计取舍。
	if v, _ := f.Get("s", "name"); v != "x  # 说明" {
		t.Errorf("name = %q，# 不在注释剥离范围内（设计如此）", v)
	}
}

// 但值里本来就有的分号不能当注释切掉。
// "C:\a;C:\b" 这种 PATH 风格的值很常见。
func TestSemicolonInsideValueKept(t *testing.T) {
	f := parse(t, "[s]\npath = C:\\a;C:\\b;C:\\c\n")
	want := `C:\a;C:\b;C:\c`
	if v, _ := f.Get("s", "path"); v != want {
		t.Errorf("path = %q，想要 %q", v, want)
	}
}

func TestQuotedValueUnquoted(t *testing.T) {
	f := parse(t, "[s]\na = \"  留空格  \"\nb = 'single'\n")
	if v, _ := f.Get("s", "a"); v != "  留空格  " {
		t.Errorf("a = %q，引号里的空格应该保留", v)
	}
	if v, _ := f.Get("s", "b"); v != "single" {
		t.Errorf("b = %q", v)
	}
}

func TestColonSeparator(t *testing.T) {
	f := parse(t, "[s]\nkey: value\n")
	if v, _ := f.Get("s", "key"); v != "value" {
		t.Errorf("冒号分隔也该支持，得到 %q", v)
	}
}

// 记事本存的 INI 带 BOM，不剥掉的话第一个 section 名会带上 \ufeff。
func TestBOMStripped(t *testing.T) {
	f := parse(t, "\ufeff[main]\nkey = v\n")
	if v, ok := f.Get("main", "key"); !ok || v != "v" {
		t.Errorf("带 BOM 的文件应该正常解析，得到 %q ok=%v", v, ok)
	}
	secs := f.Sections()
	if len(secs) != 1 || secs[0] != "main" {
		t.Errorf("section = %q，BOM 没剥干净", secs)
	}
}

func TestGetInt(t *testing.T) {
	f := parse(t, "[s]\nport = 8080\nbad = abc\n")
	if n, ok := f.GetInt("s", "port"); !ok || n != 8080 {
		t.Errorf("port = %d ok=%v", n, ok)
	}
	if _, ok := f.GetInt("s", "bad"); ok {
		t.Error("非数字不该解析成功")
	}
}

func TestGetBool(t *testing.T) {
	f := parse(t, "[s]\na=true\nb=yes\nc=1\nd=on\ne=false\nf=no\ng=0\nh=off\ni=maybe\n")
	for _, k := range []string{"a", "b", "c", "d"} {
		if v, ok := f.GetBool("s", k); !ok || !v {
			t.Errorf("%s 应该是 true，得到 %v ok=%v", k, v, ok)
		}
	}
	for _, k := range []string{"e", "f", "g", "h"} {
		if v, ok := f.GetBool("s", k); !ok || v {
			t.Errorf("%s 应该是 false，得到 %v ok=%v", k, v, ok)
		}
	}
	if _, ok := f.GetBool("s", "i"); ok {
		t.Error("maybe 不是布尔值")
	}
}

func TestSetExisting(t *testing.T) {
	f := parse(t, sample)
	if added := f.Set("server", "port", "9090"); added {
		t.Error("已有的键应该是更新不是新增")
	}
	if v, _ := f.Get("server", "port"); v != "9090" {
		t.Errorf("port = %q，想要 9090", v)
	}
}

// 这是本工具存在的意义：改值不能把注释和排版冲掉。
func TestSetPreservesComments(t *testing.T) {
	f := parse(t, sample)
	f.Set("server", "port", "9090")

	out := render(t, f)

	for _, want := range []string{"; 全局设置", "[server]", "[log]", "9090"} {
		if !strings.Contains(out, want) {
			t.Errorf("输出里应该保留 %q，实际:\n%s", want, out)
		}
	}
	if strings.Contains(out, "8080") {
		t.Errorf("旧值 8080 应该没了:\n%s", out)
	}
	// 行尾注释也要跟着留下来
	if !strings.Contains(out, "监听端口") {
		t.Errorf("行尾注释应该保留:\n%s", out)
	}
}

// 没改的行必须一个字节都不变。
func TestWriteToUnchangedIsIdentical(t *testing.T) {
	f := parse(t, sample)
	if got := render(t, f); got != sample {
		t.Errorf("没做任何修改时输出应该和输入一致\n--- 得到 ---\n%s\n--- 想要 ---\n%s",
			got, sample)
	}
}

// 新键必须落在对应 section 内部，不能跑到文件末尾去。
func TestSetNewKeyGoesIntoRightSection(t *testing.T) {
	f := parse(t, sample)
	if added := f.Set("server", "timeout", "30"); !added {
		t.Error("新键应该报告为新增")
	}

	out := render(t, f)

	iServer := strings.Index(out, "[server]")
	iTimeout := strings.Index(out, "timeout")
	iLog := strings.Index(out, "[log]")
	if !(iServer < iTimeout && iTimeout < iLog) {
		t.Errorf("timeout 应该在 [server] 和 [log] 之间，实际:\n%s", out)
	}

	// 重新解析确认归属正确
	f2 := parse(t, out)
	if v, ok := f2.Get("server", "timeout"); !ok || v != "30" {
		t.Errorf("重新解析后 server.timeout = %q ok=%v", v, ok)
	}
	if _, ok := f2.Get("log", "timeout"); ok {
		t.Error("timeout 跑到 [log] 里去了")
	}
}

func TestSetCreatesNewSection(t *testing.T) {
	f := parse(t, sample)
	f.Set("cache", "size", "100")

	out := render(t, f)
	f2 := parse(t, out)
	if v, ok := f2.Get("cache", "size"); !ok || v != "100" {
		t.Errorf("新建 section 失败: %q ok=%v\n%s", v, ok, out)
	}
}

// 值里有分号或前后空格时，写出去必须加引号，否则读回来就变样了。
func TestSetRoundTripsTrickyValues(t *testing.T) {
	tricky := []string{
		`C:\a;C:\b`,
		"  前后有空格  ",
		"带#井号",
		"普通值",
		"",
	}
	for _, want := range tricky {
		f := parse(t, "[s]\nk = old\n")
		f.Set("s", "k", want)

		out := render(t, f)
		f2 := parse(t, out)
		got, _ := f2.Get("s", "k")
		if got != want {
			t.Errorf("往返后 %q 变成了 %q\n写出的内容: %s", want, got, out)
		}
	}
}

func TestDelete(t *testing.T) {
	f := parse(t, sample)
	if !f.Delete("server", "port") {
		t.Fatal("删除应该成功")
	}
	if _, ok := f.Get("server", "port"); ok {
		t.Error("删完还能读到")
	}
	if f.Delete("server", "port") {
		t.Error("重复删除应该返回 false")
	}
	// 别把同 section 的其他键误删
	if _, ok := f.Get("server", "host"); !ok {
		t.Error("host 被误删了")
	}
}

func TestSections(t *testing.T) {
	f := parse(t, sample)
	got := f.Sections()
	want := []string{"server", "log"}
	if len(got) != len(want) {
		t.Fatalf("sections = %v，想要 %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("sections = %v，想要 %v（顺序也要一致）", got, want)
		}
	}
}

func TestKeys(t *testing.T) {
	f := parse(t, sample)
	got := f.Keys("log")
	want := []string{"level", "file"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("keys = %v，想要 %v", got, want)
	}
}

func TestAllIsSorted(t *testing.T) {
	f := parse(t, sample)
	all := f.All()
	for i := 1; i < len(all); i++ {
		if all[i-1].Name > all[i].Name {
			t.Fatalf("All 应该按名字排序，%q 排在了 %q 前面",
				all[i-1].Name, all[i].Name)
		}
	}
}

// 没有分隔符的垃圾行不能让整个文件解析失败，也不能被丢掉。
func TestGarbageLinePreserved(t *testing.T) {
	src := "[s]\n这是一行没有等号的内容\nk = v\n"
	f := parse(t, src)
	if v, _ := f.Get("s", "k"); v != "v" {
		t.Error("垃圾行之后的键应该还能读到")
	}
	if !strings.Contains(render(t, f), "这是一行没有等号的内容") {
		t.Error("看不懂的行也要原样留着，不能丢用户数据")
	}
}

func TestEmptyFile(t *testing.T) {
	f := parse(t, "")
	if len(f.Sections()) != 0 {
		t.Error("空文件不该有 section")
	}
	f.Set("a", "b", "c")
	out := render(t, f)
	f2 := parse(t, out)
	if v, ok := f2.Get("a", "b"); !ok || v != "c" {
		t.Errorf("往空文件写入失败: %q\n%s", v, out)
	}
}

func TestSplitName(t *testing.T) {
	cases := []struct{ in, sec, key string }{
		{"server.port", "server", "port"},
		{"port", "", "port"},
		{"log.file.path", "log", "file.path"}, // 只按第一个点拆
	}
	for _, c := range cases {
		sec, key := splitName(c.in)
		if sec != c.sec || key != c.key {
			t.Errorf("splitName(%q) = (%q,%q)，想要 (%q,%q)",
				c.in, sec, key, c.sec, c.key)
		}
	}
}

func TestCLIGetSetDel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.ini")
	if err := os.WriteFile(path, []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := run([]string{"get", path, "server.port"}, &buf); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(buf.String()) != "8080" {
		t.Errorf("get = %q", buf.String())
	}

	buf.Reset()
	if err := run([]string{"set", path, "server.port", "9090"}, &buf); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := run([]string{"get", path, "server.port"}, &buf); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(buf.String()) != "9090" {
		t.Errorf("set 之后 get = %q", buf.String())
	}

	// 落盘的文件里注释还在吗
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "; 全局设置") {
		t.Errorf("写盘后注释丢了:\n%s", b)
	}

	buf.Reset()
	if err := run([]string{"del", path, "server.port"}, &buf); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := run([]string{"get", path, "server.port"}, &buf); err == nil {
		t.Error("删掉之后 get 应该报错")
	}
}

func TestCLIErrors(t *testing.T) {
	var buf bytes.Buffer
	cases := [][]string{
		{},
		{"没这个命令"},
		{"get"},
		{"get", "只有一个参数"},
		{"set", "a.ini", "k"},
		{"get", filepath.Join(t.TempDir(), "不存在.ini"), "a.b"},
	}
	for _, args := range cases {
		buf.Reset()
		if err := run(args, &buf); err == nil {
			t.Errorf("参数 %v 应该报错", args)
		}
	}
}

// 写文件要保住原来的权限位，别把 600 的配置放宽成 644。
func TestSaveKeepsPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.ini")
	if err := os.WriteFile(path, []byte(sample), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := run([]string{"set", path, "server.port", "1"}, &buf); err != nil {
		t.Fatal(err)
	}

	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if before.Mode().Perm() != after.Mode().Perm() {
		t.Errorf("权限从 %v 变成了 %v", before.Mode().Perm(), after.Mode().Perm())
	}
}

// 写完不能在目录里留下临时文件。
func TestSaveLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.ini")
	if err := os.WriteFile(path, []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := run([]string{"set", path, "a.b", "c"}, &buf); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("目录里应该只剩配置文件，实际有 %v", names)
	}
}
