# Turbo Blog 桌面端效果图

六张效果图覆盖四个页面，首页和问答页各保留两版。插画由 image_gen 生成，中文和图标由浏览器排版。

| 文件 | 设计场景 |
| --- | --- |
| [首页](01-home.png) · [第二版](01-home-v2.png) | 首页保留「写下正在发生的想法。」，访客可按技术、札记、生活浏览文章。 |
| [阅读页](02-reading.png) | 阅读《把个人博客做轻一点》，侧边显示目录、进度、评论入口和延伸阅读。 |
| [知识问答](03-ask.png) · [第二版](03-ask-v2.png) | 知识问答显示文章引用和追问入口。 |
| [编辑器](04-editor.png) | 写作页同时显示《周末的低速时刻》的 Markdown 原文和图文预览。 |

图中沿用了博客的文章标题，部分正文、问答与数据为示例。新增的目录、阅读进度、对话历史、自动保存与分栏预览等仅为设计提案。

## 插画生成提示词

### 首页与问答侧栏

使用仓库中的 [`legacy/web/assets/avatar-blue-anime.png`](../../../legacy/web/assets/avatar-blue-anime.png) 作为人物参考。

Use case: illustration-story. Ultra-wide panoramic 3:1 horizontal banner art, borderless. Use the attached avatar as a character reference only. Create a fresh lush Japanese animation background painting of the young adult author with her same cobalt blue shoulder-length hair, blue eyes and white hoodie with blue trim. Far right, centered at x=73%, we see her from the side, facing left with an intent gentle smile, leaning slightly toward her open silver laptop, hands typing at a honey-colored wooden desk by a wide open picture window looking onto the shimmering azure ocean and a summer coastal hillside town; a half full glass of iced lemon tea and a small potted trailing plant, sunlit curtain billowing at far right. Mid-distance is a distant headland and puffy cumulus clouds and a couple of small soaring seabirds. Cel shading, intricate delicate ink lines, fine expressive brushwork, airy cinematic sunlight, gorgeous color design, clean clear blue and seafoam with warm sunshine and accents of saturated ultramarine and touches of fresh green. Composition for a very wide web banner: zoomed out, entire head within the central 65% of the height, plenty of sky above, desk and laptop visible, all detailed action on the right. The left 42% must be bright negative space of very light pastel sky and pale clouds near white, tranquil, no objects or lines, seamless into the more vivid right side. No type, no letters, no markings, no interface, no circle or frame, no logo, no watermark.

### 技术文章与生活文章封面

Use case: illustration-story. An editorial two-panel art diptych, landscape page in 3:2 proportion, divided precisely into two equally tall full-bleed horizontal landscape illustrations stacked one ABOVE the other, each an ultrawide panorama with 3:1 aspect ratio. No border or gutter between them. Both are exquisite sunny Japanese animation background paintings. Top half: close view of a slim open dark blue laptop showing tiny abstract code editor marks, coffee cup and stack of two design books on a light birch desk by a large bright window overlooking a beautiful blue bay and headlands, indoor leafy plants framing edges, soft sunlit curtain. Laptop is centered. Airy turquoise and cobalt blue with touches of warm sunlight on wood, bright and crisp, high contrast. Bottom half: a gorgeous nostalgic tiny turquoise-and-cream electric commuter train with a narrow golden stripe passing left to right along a curved railway by the sparkling azure ocean at glowing late afternoon, a coastal village in the distance, bright peach pink cloud formations against powder blue sky, yellow wildflowers and deep green on the embankment. Panoramic view from a hillside, train near center, overhead wires, cinematic light and reflections. Both illustrations have masterful composition with focal points in central half, lively confident brushwork, delicate hand-drawn details, clean fresh color. No people, no typography, no legible text, no signatures, no watermark. Two horizontal strips, equal heights, stacked vertically, full bleed.

### 札记封面

Use case: illustration-story. Horizontal 16:9 full bleed editorial cover painting in meticulous hand-painted contemporary Japanese anime background style. Peaceful overhead view of an open cream notebook with a thin blue ribbon bookmark and a navy pen resting diagonally across the pages on a warm pale oak table. Dappled leaf shadows in afternoon sunlight, white enamel cup filled with tea next to it, a small sprig of white daisies and fresh green leaves, mint green edge of a book, tiny illegible pencil lines on one page, a charming little sketch of the ocean on the other. Natural arrangement. Focus on the luminous notebook centered in the frame, breezy saturated mint green and soft lemon yellow, creamy warm color palette, lyrical and homely, crisp fine linework, vivid editorial color design, soft shadows. No people, no text, no typography, no branding, no watermark.
