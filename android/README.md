# 起点聚合网盘搜索 · Android 版

轻量安卓搜索 App，只保留搜索与打开链接，安装包约 1.2 MB。

## 功能

- 输入关键词搜索，合并展示分类、网盘平台和可用状态
- 带提取码的结果自动拼码打开，支持一键复制完整链接
- 支持夸克、百度、UC、移动云盘、阿里云盘、115、123、天翼、迅雷、PikPak 等常见网盘
- 不含 AI 调用、收藏、API 密钥与设置

## 构建

环境要求：JDK 17、Android SDK（compileSdk 37），Gradle 9.4.1。

```bash
cd android
gradle assembleRelease
```

产物位置：`android/app/build/outputs/apk/release/app-release.apk`。

当前 release 配置使用本地 debug keystore 签名，开启 R8 代码压缩和资源收缩。
