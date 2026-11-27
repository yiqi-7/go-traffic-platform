# Frontend Visual References

Last checked: 2026-11-27

## Page direction

- 镭射箔 style brief（项目内用户提供）
  - 作为当前全站视觉基准：近黑印张、银箔面板、共享灯光和局部衍射光谱。
  - 交通流线使用单一 Canvas 计算光谱颜色，保留银底，不使用平移彩虹渐变或循环 hue-rotate。
  - 参考实现细节记录在 [../DESIGN.md](../DESIGN.md)。

- MotionSites `Data Signal`: https://motionsites.org/zh/prompts/data-signal
  - Public catalog describes a dark, glass-like SaaS page with a full-bleed video background and red/blue accents.
  - Adapted as a dark, high-contrast traffic operations workspace with live flow, hotspot, trend and alert content.
- MotionSites `Forecast Center`: https://motionsites.org/zh/prompts/forecast-center
  - Public catalog describes a glass-like productivity dashboard with a header, dashboard and sidebar, plus carousel and entrance motion.
  - Adapted only for panel hierarchy and restrained app motion; the traffic platform keeps its own data and task flows.
- Aceternity `Background Beams`: https://ui.aceternity.com/components/background-beams
  - Reference for line-based atmospheric depth around the primary work surface.
- Aceternity `Timeline`: https://ui.aceternity.com/components/timeline
  - Reference for making the operations history read as a connected event sequence.

No MotionSites prompt text, Aceternity source code, brand assets or page copy was copied into this project. The local prompt is an original brief based on public page descriptions and the traffic PRD. Aceternity's item licenses apply to its source items; this project uses visual reference only.

## Adapted components

- React Bits `Flux Lines`: https://www.reactbits.dev/backgrounds/flux-lines
  - GitHub source: https://github.com/DavidHDev/react-bits/tree/424f86f38cc9581653c6d3c4e241a5fff2b91b16/src/ts-default/Backgrounds/FluxLines
  - Recreated as a smaller canvas line field with pointer influence to keep the dashboard responsive and avoid a WebGL dependency.
- React Bits `Spotlight Card`: https://www.reactbits.dev/components/spotlight-card
  - GitHub source: https://github.com/DavidHDev/react-bits/tree/424f86f38cc9581653c6d3c4e241a5fff2b91b16/src/ts-default/Components/SpotlightCard
  - Recreated with CSS pointer coordinates, a soft highlight and a restrained border sheen.
- Uiverse button by 0x-Sarthak: https://github.com/uiverse-io/galaxy/blob/adbd2adde0a299a3956ea288fb444ec01891ca41/Buttons/0x-Sarthak_hungry-penguin-30.html
  - Adapted for the dashboard refresh action; dimensions, accent color and label are changed for the product.
- Anime.js 4.5.0: https://animejs.com/
  - Used for page entrance sequencing and the central hotspot pulse. Reduced-motion settings disable ambient motion.

React Bits is distributed under MIT + Commons Clause. It permits use as part of an application or website, with the copyright and license notice retained, and restricts selling, sublicensing or redistributing the components themselves. Uiverse Galaxy is MIT licensed. Anime.js is MIT licensed. See [third-party licenses](third-party-licenses.md).

## Verification limits

- The reference sites were checked through their public page descriptions, component documentation and source/license pages on the date above.
- No original third-party page screenshot, private content or paid prompt was copied into the project.
- The implemented page still needs a rendered desktop and mobile browser review before deployment.
