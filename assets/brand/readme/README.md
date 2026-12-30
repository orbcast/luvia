# README 概念图

本目录存放根目录 [README.md](../../../README.md) 使用的正式概念视觉素材，严格按桌面端 `apps/desktop` 实际已开发的页面布局、配色 Token、字体与 Tabler 图标还原绘制，但使用原创无版权风景摄影作为占位画面，**不是**包含第三方剧照的实机截图。

| 文件 | 尺寸与格式 | 用途 |
| --- | --- | --- |
| `hero-concept.webp` | 1600×1000 WebP（q92，80 KB） | README 顶部主视觉：还原桌面端「发现页」深色模式（顶部五词胶囊导航、左侧竖版小封面、右侧标题与三枚操作按钮、轮播圆点及底部继续观看） |
| `design-concept.webp` | 1600×920 WebP（q92，111 KB） | README 设计理念图：还原桌面端「发现页」深浅双主题（暖调深色取色 vs 40% 提亮浅色留白） |
| `library-concept.webp` | 1600×920 WebP（q92，174 KB） | README 资源库展示图：还原桌面端「资源库」深浅双主题（大标题与分类胶囊、双行筛选栏、六列无框 3:4 海报墙与状态角标） |

## 来源、生成与授权

- **来源与生成**：布局结构、间距与交互元素核对自 `apps/desktop` 实际运行画面与 [DESIGN.md](../../../DESIGN.md)（`Red Hat Display` / `Red Hat Text`、`Noto Sans CJK SC` 与 `assets/ui-icons/tabler/` 的真实 SVG 图标）；海报与剧照使用原创无文字、无人物的风景摄影素材，避免在公开仓库中引入第三方版权剧照；最终以 headless Chrome 渲染后由 Pillow 按 `quality=92, method=6` 转为 WebP。
- **授权**：随项目自有素材适用根目录 [MITNC-1.0](../../../LICENSE) 协议。
- **使用边界**：这些图片忠实展示实际 UI 结构与视觉气质，但不作为第三方片源可用性、真实内容或平台渲染回归的测试证据。
