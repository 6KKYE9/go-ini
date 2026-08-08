# go-ini

一堆文本要处理，开编辑器点来点去太慢，命令行一把梭最省事。

命令行读写 INI 配置文件，**改完注释和排版原样保留**。

写脚本改配置时用 sed/正则替换很容易翻车：同名的键在别的 section 下、
注释掉的行也被改了、值里带特殊字符。这个工具认 INI 的结构，不会误伤。

```powershell
go run . get  app.ini server.port          # 读
go run . set  app.ini server.port 9090     # 改（不存在就新增）
go run . del  app.ini server.port          # 删
go run . list app.ini                      # 列出全部
go run . list app.ini server               # 只看某一节
go run . keys app.ini server               # 只列键名
go run . sections app.ini                  # 列出所有节
```

## 不会毁掉你的文件

大部分 INI 库读进来是个 map，写出去就成了机器生成的样子——
注释没了，空行没了，键的顺序也变了。手工攒了很久的配置文件被这么洗一遍很难受。

这里的做法是把每一行原样留着，只重写真正改动的那一行：

```ini
; 全局设置              ← 留着
name = demo

[server]
host = 127.0.0.1
port = 9090   ; 监听端口   ← 值从 8080 改成了 9090，行尾注释还在
```

没做任何修改时，输出和输入**逐字节相同**。

## 处理的几个坑

**值里的分号不是注释**

```ini
path = C:\a;C:\b;C:\c       ; 这个才是注释
```

只有分号前面有空白时才算注释起始，所以上面的 `path` 完整读成 `C:\a;C:\b;C:\c`。

**新键会插进正确的节里**

`set app.ini server.timeout 30` 不会把 `timeout` 追加到文件末尾
（那样它就归到最后一个 section 名下了），而是插在 `[server]` 段内部。

**特殊值往返不变形**

前后带空格、含 `;` 或 `#` 的值写出去时会自动加引号，
不然读回来就被 trim 掉或者被当成注释截断了。

**记事本的 BOM**

Windows 记事本存的 INI 常带 BOM，不剥掉的话第一个 section 名会变成
`\ufeff[main]`，怎么查都查不到。这里会自动去掉。

**看不懂的行原样留着**

既不是注释也没有等号的行不会被丢弃——那是用户的数据，不该由工具决定删掉。

## 其他

- `key = value` 和 `key: value` 都认
- 布尔值认 `true/yes/on/1` 和 `false/no/off/0`
- 写文件是原子的（临时文件 + rename），中途断电不会把配置弄丢
- 会保持原文件的权限位，不会把 600 的配置放宽成 644
- 键名里可以有点：`log.file.path` 拆成 section=`log`、key=`file.path`

## 测试

```powershell
go test ./...
```
