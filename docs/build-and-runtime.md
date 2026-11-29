# 构建方式与运行时体积/内存（实测结论）

## 结论（先说重点）

正式构建使用 **`CGO_ENABLED=0` + `-ldflags "-s -w"`（静态链接 + strip）**，`make build` 已固化此配置。

- **不要再用动态链接（cgo）**：本项目没有用到任何 cgo 库，开 cgo 唯一影响是 `net` 包走 libc 的 `getaddrinfo`。动态版并不更小，反而略大，且依赖目标机 glibc 版本，可移植性差。
- **真正让二进制变小的是 strip，不是静态链接**。
- **strip 对稳态吞吐没有影响**，但能降低文件体积、启动时间和常驻内存——没有理由不开。

---

## 受控实验：同一份代码的四种构建组合

同一 commit、同一台机器，只改构建参数：

| 组合 | 精确字节 | 约 |
|---|---:|---:|
| `CGO_ENABLED=0` 静态 + strip | 8,888,480 | 8.5 MB |
| `CGO_ENABLED=0` 静态 + debug | 12,962,098 | 12.4 MB |
| `CGO_ENABLED=1` 动态 + strip | 8,933,639 | 8.5 MB |
| `CGO_ENABLED=1` 动态 + debug | 13,030,096 | 12.4 MB |

**解读：**

1. **strip 是决定体积的因素**：带 debug 12.4~13 MB，strip 后 8.5 MB，减少约 31%。删掉的是 DWARF 调试信息和符号表，与链接方式无关。
2. **链接方式几乎不影响体积**：同为 strip 时，静态比动态还**小 45 KB**（动态版要额外保留 `.dynamic`/`.dynsym`、重定位信息和动态链接器桩）。"静态链接反而更大/更小"的直觉在这里不成立——差距可以忽略，但方向是静态略小。
3. 项目早期那个 7.3 MB 的旧二进制之所以更小，是因为**代码本身更旧**且同时做了静态+strip，不是"静态链接"带来的。

---

## 线上实测：优化前后（dedirock，真实流量）

| 指标 | 优化前（动态+debug，13 MB） | 优化后（静态+strip，8.5 MB） | 改善 |
|---|---:|---:|---:|
| 文件大小 | 13,029,977 B | 8,888,480 B | **-32%** |
| 常驻内存 RSS | 13,672 kB | 9,868 kB | **-28%** |
| 峰值 RSS (VmHWM) | 16,864 kB | 9,868 kB | -7 MB |
| 虚拟内存 VSZ | 1,713,484 kB | 1,266,788 kB | -447 MB |
| 启动到首次响应 | 32 ms | 27 ms | -5 ms |

**为什么 RSS 会降？** debug 版映射到进程地址空间的只读段更大（含 DWARF 数据），虽不会全部主动访问，但页表映射和预读会驻留部分物理页。strip 后这部分消失。

**为什么 VSZ 有 1.2~1.7 GB 但 RSS 只有 ~10 MB？** Go runtime 启动时预留大块虚拟地址空间给 GC 堆，只有实际写入时才分配物理页。VSZ 是"账面额度"，RSS 才是真实占用。这不是内存泄漏。

---

## 性能影响

**稳态吞吐：无可测量差异。**

压测条件：dedirock → 本机（huoyun），300 个 HTTPS 请求，20 并发，真实跨洋链路。

```
requests=300 ok=300 fail=0
rps=68.8  p50=181ms  p90=438ms  p99=980ms
```

p50 181 ms 中约 161 ms 是跨洋网络 RTT，代理本身处理在毫秒级。瓶颈在网络，不在代理。strip/静态链接只改变代码的"包装"，不改变热路径逻辑，因此对稳态吞吐无影响。

**启动/内存：有实测收益**（见上表），这对单二进制小服务是实打实的。

---

## 可移植性

- 静态版 `statically linked`，不依赖目标机 glibc/musl 版本，拷到任何 Linux amd64 都能跑（家里 OpenWrt / Ubuntu / 各种 VPS 通用）。
- 动态版依赖 `libc.so.6` + `ld-linux-x86-64.so.2`，编译机与目标机 glibc 版本不匹配时可能无法启动。
- `CGO_ENABLED=0` 使用 Go 纯实现的 DNS resolver，避免 libc resolver 的跨平台差异。

---

## 动态链接库的内存共享：能共享，但对本项目无实际价值

**技术上**：动态链接的 `.so`（如 libc.so）在物理内存里只保留一份代码页，多个进程各自 mmap 到自己的地址空间。这是动态链接的设计初衷——多个程序都用 libc 时省内存。

**但在这个项目里不成立：**

1. **共享需要多个进程用同一个 .so**。dedirock 上只有 gatego-proxy（Go）和 dr-demo.py（Python）。开 cgo 时 gatego-proxy 会链 libc.so，Python 也用 libc.so，物理页确实共享——但 libc.so 代码段本来就 ~1.8 MB，边际收益极小。

2. **静态版每个进程映射自己的二进制文件段**。实测当前进程：

   ```
   VmRSS: 10740 kB   RssAnon: 2520 kB   RssFile: 8220 kB   VmLib: 8 kB
   # /proc/<pid>/maps 中 .so 映射数: 0
   ```
   `RssFile` 是二进制自身的只读映射页；优化前的 debug 版这部分是 10288 kB。二进制小了，这部分自然就小了。单实例场景下 "共享 .so" 省下的那点内存远不如直接把二进制做小来得实在。

3. **cgo 的 CPU 开销是负面的**：
   - 启动时 `ld.so` 要做符号解析和重定位（我们测到的 5ms 启动差距里有一部分就是这个）
   - 稳态运行时每次 cgo 调用要跨越 Go/C 栈边界；`CGO_ENABLED=0` 用纯 Go resolver，没有这个开销

**结论**：动态链接的"跨进程共享内存"是真实存在的能力，但只在"多个进程都用同一批大 .so"（如桌面环境里几十个进程共享 Qt/GTK）时才显著。对单二进制、单实例的服务部署场景，静态+strip 在体积、内存、启动、可移植性上全面占优，没有理由选动态。

---

## 怎么判断一个二进制是不是 debug / 动态

```bash
file dist/gatego-proxy
# 静态+strip: statically linked, stripped
# 动态+debug: dynamically linked, interpreter /lib64/ld-linux-x86-64.so.2, with debug_info, not stripped

ldd dist/gatego-proxy
# 静态: "not a dynamic executable"
# 动态: 列出 libc.so.6 / ld-linux
```

---

## 什么时候需要临时编 debug 版

strip 后 Go 的 panic 堆栈仍然带函数名（`pclntab` 不受 `-s -w` 影响），日常排障够用。只有需要用 `dlv` 做源码级断点调试时才编一个不 strip 的版本：

```bash
CGO_ENABLED=0 go build -o dist/gatego-proxy-debug ./cmd/gatego-proxy
```

这种版本**只用于本地调试，不进正式部署**。

---

## 构建命令（Makefile 已固化）

```make
LDFLAGS := -ldflags "-s -w -X main.version=$(VERSION)"

build: web-build
	CGO_ENABLED=0 go build $(LDFLAGS) -o dist/gatego-proxy ./cmd/gatego-proxy
```

日常只需 `make build`，产物即为精简静态版。
