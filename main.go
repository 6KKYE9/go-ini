// go-ini：命令行读写 INI 配置文件。
//
// 写脚本时想改配置里的一个值，用 sed/正则替换很容易误伤
// （同名的键在别的 section 下、注释掉的行、值里带特殊字符）。
// 这个工具认 INI 的结构，改完还能把注释和排版原样留着。
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func usage(out io.Writer) {
	fmt.Fprintln(out, `用法: go-ini <命令> [参数]

  get    <文件> <section.key>          读一个值
  set    <文件> <section.key> <值>     改一个值（不存在就新增）
  del    <文件> <section.key>          删一个键
  list   <文件> [section]              列出全部或某节的键值
  keys   <文件> <section>              只列键名
  sections <文件>                      列出所有 section

section 可以省略，表示文件开头没有归属的那部分，写成 ".key" 或直接 "key"。

例子:
  go-ini get app.ini server.port
  go-ini set app.ini server.port 8080
  go-ini list app.ini server`)
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		usage(out)
		return fmt.Errorf("请指定命令")
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "-h", "--help", "help":
		usage(out)
		return nil
	case "get":
		return cmdGet(rest, out)
	case "set":
		return cmdSet(rest, out)
	case "del", "delete", "rm":
		return cmdDel(rest, out)
	case "list", "ls":
		return cmdList(rest, out)
	case "keys":
		return cmdKeys(rest, out)
	case "sections":
		return cmdSections(rest, out)
	default:
		usage(out)
		return fmt.Errorf("未知命令 %q", cmd)
	}
}

// splitName 把 "server.port" 拆成 section 和 key。
// 只按第一个点拆——键名里可能还有点（比如 log.file.path）。
func splitName(s string) (section, key string) {
	i := strings.Index(s, ".")
	if i < 0 {
		return "", s
	}
	return s[:i], s[i+1:]
}

func load(path string) (*File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}

func cmdGet(args []string, out io.Writer) error {
	if len(args) != 2 {
		return fmt.Errorf("用法: go-ini get <文件> <section.key>")
	}
	f, err := load(args[0])
	if err != nil {
		return err
	}
	sec, key := splitName(args[1])
	v, ok := f.Get(sec, key)
	if !ok {
		// 用退出码区分"没这个键"和"读文件失败"，脚本里好判断。
		return fmt.Errorf("没有找到 %s", args[1])
	}
	fmt.Fprintln(out, v)
	return nil
}

func cmdSet(args []string, out io.Writer) error {
	if len(args) != 3 {
		return fmt.Errorf("用法: go-ini set <文件> <section.key> <值>")
	}
	path := args[0]
	f, err := load(path)
	if err != nil {
		return err
	}
	sec, key := splitName(args[1])
	added := f.Set(sec, key, args[2])
	if err := save(path, f); err != nil {
		return err
	}
	if added {
		fmt.Fprintf(out, "已新增 %s = %s\n", args[1], args[2])
	} else {
		fmt.Fprintf(out, "已更新 %s = %s\n", args[1], args[2])
	}
	return nil
}

func cmdDel(args []string, out io.Writer) error {
	if len(args) != 2 {
		return fmt.Errorf("用法: go-ini del <文件> <section.key>")
	}
	path := args[0]
	f, err := load(path)
	if err != nil {
		return err
	}
	sec, key := splitName(args[1])
	if !f.Delete(sec, key) {
		return fmt.Errorf("没有找到 %s", args[1])
	}
	if err := save(path, f); err != nil {
		return err
	}
	fmt.Fprintf(out, "已删除 %s\n", args[1])
	return nil
}

func cmdList(args []string, out io.Writer) error {
	if len(args) < 1 || len(args) > 2 {
		return fmt.Errorf("用法: go-ini list <文件> [section]")
	}
	f, err := load(args[0])
	if err != nil {
		return err
	}
	if len(args) == 2 {
		sec := args[1]
		keys := f.Keys(sec)
		if len(keys) == 0 {
			return fmt.Errorf("section %q 不存在或没有键", sec)
		}
		for _, k := range keys {
			v, _ := f.Get(sec, k)
			fmt.Fprintf(out, "%s = %s\n", k, v)
		}
		return nil
	}
	for _, kv := range f.All() {
		fmt.Fprintf(out, "%s = %s\n", kv.Name, kv.Value)
	}
	return nil
}

func cmdKeys(args []string, out io.Writer) error {
	if len(args) != 2 {
		return fmt.Errorf("用法: go-ini keys <文件> <section>")
	}
	f, err := load(args[0])
	if err != nil {
		return err
	}
	for _, k := range f.Keys(args[1]) {
		fmt.Fprintln(out, k)
	}
	return nil
}

func cmdSections(args []string, out io.Writer) error {
	if len(args) != 1 {
		return fmt.Errorf("用法: go-ini sections <文件>")
	}
	f, err := load(args[0])
	if err != nil {
		return err
	}
	for _, s := range f.Sections() {
		fmt.Fprintln(out, s)
	}
	return nil
}

// save 原子地写回文件。
//
// 直接 os.Create 覆盖的话，写到一半断电或磁盘满，用户的配置文件就没了。
// 配置文件丢了往往比程序崩溃更麻烦——它通常是手工攒了很久的。
func save(path string, f *File) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".ini-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() {
		if name != "" {
			tmp.Close()
			os.Remove(name)
		}
	}()

	if err := f.Render(tmp); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// 保持原文件的权限位，别把 600 的配置改成 644。
	if st, err := os.Stat(path); err == nil {
		if err := os.Chmod(name, st.Mode().Perm()); err != nil {
			return err
		}
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	name = ""
	return nil
}
