# 0027 按画面字节回收解码帧，限制内存缓冲，后台停止轮播

- 状态：已采纳
- 日期：2026-12-27

## 背景

播放时内存不断升高，可达数 GB。MyGo 1.0.0-beta.15 的 macOS 引擎每帧取一个 `CVPixelBuffer`，由 `PicturePixelBuffer` 再持有一次，而这次持有只在 `runtime.AddCleanup` 里释放，也就是要等 Go 垃圾回收。Go 堆只看见几百字节，实际画面 1080p 约 3 MB、4K 约 12 MB；堆增长慢，两次回收相隔十五秒以上，其间的画面全部留着。这些内存记在系统解码进程 `VTDecoderXPCService` 名下，只看 Luvia 自己的占用或 Go 的 pprof 都发现不了。

另有一处较慢的增长：AVPlayer 的前向缓冲不设上限，本机代理给得多快它就读多快，把磁盘缓存里已有的媒体又在内存里存一份。

闲时的开销来自发现页轮播：每次切换重画整窗约一秒并重新解码一张剧照，窗口退到后台也照常进行。

## 决定

**按画面实际大小计数，到量就回收**（`internal/player/frames.go`）。播放器每 200 毫秒查看引擎时，用尺寸、帧率和经过的时间累计画面字节，满 24 MiB 就在后台执行一次 `runtime.GC()`，同时最多一次。暂停时不计。帧率取自 `AVPlayerItemTrack.currentVideoFrameRate`，未知时按 60 计。只在 macOS 启用：Windows 引擎复用三张纹理，Linux 引擎用固定的环。

**AVPlayer 只在内存里缓冲 10 秒**（`buffer_darwin.go` 设 `preferredForwardBufferDuration`），更远的由磁盘缓存提前取，见 [ADR 0026](0026-playback-transfer-and-seeking.md)。没有缓存代理时不限制。

**窗口不在最前时轮播停下**，回到最前后重新计时。

## 后果

本机（Mac16,11，1440 × 810 播放窗口）用本地 30 帧测试片实测：4K 时解码进程由最高 6670 MB 降为稳定约 346 MB，1080p 由 10 秒内升到 1752 MB 且仍在增长降为约 100 MB；Luvia 自身约 245 至 255 MB。1080p HLS 连播一分钟时 Luvia 自身由 311 MB 降为 267 MB；二倍速连播超过三分钟片长后停在约 273 MB，此时 AVPlayer 共留 45 秒媒体，其中约 35 秒是已播过的，供回退。播放时的 CPU 没有明显变化，约为单核的 14%。后台闲置 CPU 由约 2.6% 降为 0.1% 以下。

代价是播放时每秒最多五次垃圾回收，堆约 20 MB 时单次停顿不到 0.1 毫秒。4K 时每次查看之间就有约 75 MB 画面，再降要更密的回收或引擎自己释放。Luvia 自身占用里约 108 MB 是 Metal 驱动持有的内存，应用层无法减少。

MyGo 改为确定性释放画面后，应删除这套计数。升级 MyGo 时先看 `ui/video/picture_darwin.go`。排查播放内存必须同时看 `VTDecoderXPCService`。
