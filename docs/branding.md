# WuMode 品牌与资源

产品名称统一使用 **WuMode**。Logo 采用已确认的双 Z 叠合 W、紫蓝渐变与两颗纯色星芒。

## 资源

- 主资源：[wumode.svg](../apps/web/src/assets/wumode.svg)，纯矢量路径与 SVG 渐变，不依赖字体或内嵌位图。
- 浏览器图标：[favicon.svg](../apps/web/src/assets/favicon.svg)。
- 移动端书签：[apple-touch-icon.png](../apps/web/src/assets/apple-touch-icon.png)。
- 生产构建从 `apps/web/src/assets/` 复制品牌资源，侧栏与页面图标使用同一份定稿轮廓。原型中保留一份相同 SVG。

星芒保持纯色：左 `#45158B`，右 `#0055CC`。W 保留定稿中的柔和渐变与弧形叠层边界。勿增加斜向色块或拉伸比例。

## 当前名称

- npm 工作区使用 `@wumode/*`，根包名为 `wumode-hub`。
- 使用 `wumode` 命令和 Client 随附技能，项目配置位于 `.wumode`。
- API 使用 `WuMode-Version`、`WuMode-Native`、`WuMode-Ticket-Key` 和 `X-WuMode-*`。桌面链接使用 `wumode-core://`。
- 部署前按[切换说明](../deploy/pi/MIGRATE.md)核对数据库、共享存储、备份和运行环境。
