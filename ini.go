package main

import (
	"bufio"
	"io"
	"sort"
	"strconv"
	"strings"
)

// File 是一个解析后的 INI 文件。
//
// 这里不用 map[string]map[string]string 那种最省事的结构，
// 而是把每一行原样留着。原因很实际：改一个值就把用户的注释、
// 空行、缩进全冲掉，是配置工具最让人恼火的行为。
type File struct {
	lines []*line
}

type lineKind int

const (
	kindBlank lineKind = iota
	kindComment
	kindSection
	kindPair
)

type line struct {
	kind    lineKind
	raw     string // 原样的整行，输出时优先用它
	section string // 这一行属于哪个 section（pair 和 section 行都填）
	key     string
	value   string
	// 拆开保存是为了改值时能拼回原样：前导空白 + key + 分隔符 + value + 行尾注释
	indent  string
	sep     string
	trailer string
	dirty   bool // 值被改过，raw 不能再用了
}

// Parse 读一个 INI 文件。
func Parse(r io.Reader) (*File, error) {
	f := &File{}
	sc := bufio.NewScanner(r)
	// 配置文件里偶尔有很长的一行（比如塞了一串路径），默认 64KB 不够时
	// Scanner 会直接报错退出，把整个文件读失败。给大一点。
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	cur := "" // 当前 section，文件开头的键属于空 section
	first := true
	for sc.Scan() {
		text := sc.Text()
		// 去掉 UTF-8 BOM。Windows 记事本存的 INI 常常带 BOM，
		// 不剥掉的话第一个 section 名会变成 "\ufeff[main]"，永远匹配不到。
		if first {
			text = strings.TrimPrefix(text, "\ufeff")
			first = false
		}

		l := classify(text, cur)
		if l.kind == kindSection {
			cur = l.section
		}
		f.lines = append(f.lines, l)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return f, nil
}

// classify 判断一行是什么，并把 key/value 拆出来。
func classify(text, curSection string) *line {
	l := &line{raw: text, section: curSection}
	trimmed := strings.TrimSpace(text)

	switch {
	case trimmed == "":
		l.kind = kindBlank
		return l
	case strings.HasPrefix(trimmed, ";"), strings.HasPrefix(trimmed, "#"):
		l.kind = kindComment
		return l
	case strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]"):
		l.kind = kindSection
		l.section = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
		return l
	}

	// key = value 或 key: value
	i := strings.IndexAny(text, "=:")
	if i < 0 {
		// 既不是注释也没有分隔符，当成注释原样留着，别丢数据。
		l.kind = kindComment
		return l
	}

	rawKey := text[:i]
	l.indent = rawKey[:len(rawKey)-len(strings.TrimLeft(rawKey, " \t"))]
	l.key = strings.TrimSpace(rawKey)
	if l.key == "" {
		l.kind = kindComment
		return l
	}
	l.kind = kindPair
	l.sep = string(text[i])

	rawVal := text[i+1:]
	l.value, l.trailer = splitValue(rawVal)
	return l
}

// splitValue 把值和行尾注释分开，并处理引号。
//
// 麻烦点在于 "path = C:\temp; 备份目录" 这种：分号既可能是注释起始，
// 也可能就是值的一部分。通行做法是只有分号**前面有空白**时才算注释，
// 这样 "a;b" 整体是值，而 "a ; 注释" 会被正确切开。
// 注意：# 不作为行内注释分隔符，避免把 #FF0000 这种颜色值误当注释切掉。
func splitValue(s string) (value, trailer string) {
	cut := -1
	for i := 0; i < len(s); i++ {
		if s[i] != ';' {
			continue
		}
		if i == 0 || s[i-1] == ' ' || s[i-1] == '\t' {
			cut = i
			break
		}
	}
	if cut >= 0 {
		value, trailer = s[:cut], s[cut:]
		// trailer 必须自带前导空白。只从 ';' 开始截的话，重新拼行时会得到
		// "9090; 注释"——分号前没空白，按上面的规则它就不再是注释了，
		// 再读一次整个 "9090; 注释" 都会变成值。
		if !strings.HasPrefix(trailer, " ") && !strings.HasPrefix(trailer, "\t") {
			trailer = " " + trailer
		}
	} else {
		value = s
	}

	value = strings.TrimSpace(value)
	// 引号包起来的值要脱引号，这样 "  留空格  " 能表达前后空格。
	if len(value) >= 2 {
		if (value[0] == '"' && value[len(value)-1] == '"') ||
			(value[0] == '\'' && value[len(value)-1] == '\'') {
			value = value[1 : len(value)-1]
		}
	}
	return value, trailer
}

// Get 取一个值。section 传空字符串表示文件开头那部分。
func (f *File) Get(section, key string) (string, bool) {
	for _, l := range f.lines {
		if l.kind == kindPair && l.section == section && l.key == key {
			return l.value, true
		}
	}
	return "", false
}

// GetInt 取整数值。
func (f *File) GetInt(section, key string) (int, bool) {
	v, ok := f.Get(section, key)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0, false
	}
	return n, true
}

// GetBool 取布尔值。
// INI 里的"真"写法五花八门，常见的都认一下。
func (f *File) GetBool(section, key string) (bool, bool) {
	v, ok := f.Get(section, key)
	if !ok {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on", "y":
		return true, true
	case "0", "false", "no", "off", "n":
		return false, true
	}
	return false, false
}

// Set 改一个值；键不存在就在对应 section 末尾加上。
// 返回是否是新增。
func (f *File) Set(section, key, value string) bool {
	for _, l := range f.lines {
		if l.kind == kindPair && l.section == section && l.key == key {
			l.value = value
			l.dirty = true
			return false
		}
	}
	f.insert(section, key, value)
	return true
}

// insert 把新键塞到该 section 的最后一个键后面。
//
// 直接 append 到文件末尾是不行的：那样键会跑到别的 section 底下，
// 语义就变了。得找准位置。
func (f *File) insert(section, key, value string) {
	nl := &line{
		kind:    kindPair,
		section: section,
		key:     key,
		value:   value,
		sep:     "=",
		dirty:   true,
	}

	// 找这个 section 的范围，记住最后一个非空行的位置。
	insertAt := -1
	found := section == "" // 空 section 天然存在（文件开头）
	for i, l := range f.lines {
		if l.section != section {
			continue
		}
		if l.kind == kindSection {
			found = true
			insertAt = i
			continue
		}
		found = true
		// 尾部的空行不算，新键应该插在它们前面，
		// 否则每加一个键都会在中间留一堆空行。
		if l.kind != kindBlank {
			insertAt = i
		}
	}

	if !found {
		// section 不存在，在文件末尾新建一个。
		if len(f.lines) > 0 && f.lines[len(f.lines)-1].kind != kindBlank {
			f.lines = append(f.lines, &line{kind: kindBlank, raw: ""})
		}
		f.lines = append(f.lines, &line{
			kind:    kindSection,
			section: section,
			raw:     "[" + section + "]",
		})
		f.lines = append(f.lines, nl)
		return
	}

	if insertAt < 0 {
		f.lines = append([]*line{nl}, f.lines...)
		return
	}
	f.lines = append(f.lines[:insertAt+1],
		append([]*line{nl}, f.lines[insertAt+1:]...)...)
}

// Delete 删掉一个键，返回是否删到了。
func (f *File) Delete(section, key string) bool {
	for i, l := range f.lines {
		if l.kind == kindPair && l.section == section && l.key == key {
			f.lines = append(f.lines[:i], f.lines[i+1:]...)
			return true
		}
	}
	return false
}

// Sections 返回所有 section 名，按出现顺序。
func (f *File) Sections() []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range f.lines {
		if l.kind == kindSection && !seen[l.section] {
			seen[l.section] = true
			out = append(out, l.section)
		}
	}
	return out
}

// Keys 返回某个 section 下的所有键，按出现顺序。
func (f *File) Keys(section string) []string {
	var out []string
	for _, l := range f.lines {
		if l.kind == kindPair && l.section == section {
			out = append(out, l.key)
		}
	}
	return out
}

// All 把所有键值摊平成 "section.key" -> value，按名字排序。
func (f *File) All() []KV {
	var out []KV
	for _, l := range f.lines {
		if l.kind != kindPair {
			continue
		}
		name := l.key
		if l.section != "" {
			name = l.section + "." + l.key
		}
		out = append(out, KV{Name: name, Value: l.value})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// KV 是摊平后的一条配置。
type KV struct {
	Name  string
	Value string
}

// Render 把文件写回去，没改过的行保持原样。
//
// 名字没叫 WriteTo，是因为那个名字被 io.WriterTo 占了，
// 签名必须是 (int64, error)，vet 会报警告。
func (f *File) Render(w io.Writer) error {
	bw := bufio.NewWriter(w)
	for _, l := range f.lines {
		if _, err := bw.WriteString(l.render() + "\n"); err != nil {
			return err
		}
	}
	return bw.Flush()
}

// render 生成这一行的文本。
func (l *line) render() string {
	if l.kind != kindPair || !l.dirty {
		return l.raw
	}
	sep := l.sep
	if sep == "" {
		sep = "="
	}
	v := l.value
	// 值的前后有空格、或者含注释字符时必须加引号，
	// 否则写出去再读回来就变样了（前后空格被 trim、分号后面被当注释）。
	if needsQuote(v) {
		v = `"` + v + `"`
	}
	return l.indent + l.key + " " + sep + " " + v + l.trailer
}

func needsQuote(v string) bool {
	if v == "" {
		return false
	}
	if strings.TrimSpace(v) != v {
		return true
	}
	return strings.ContainsAny(v, ";#")
}
