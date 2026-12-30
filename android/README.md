# 起点聚合网盘搜索 · Android 版

轻量安卓搜索 App，只保留搜索与打开链接，安装包约 1.3 MB。

## 功能

- 输入关键词搜索，合并展示分类、网盘平台和可用状态
- 带提取码的结果自动拼码打开，支持一键复制完整链接
- 支持夸克、百度、UC、移动云盘、阿里云盘、115、123、天翼、迅雷、PikPak 等常见网盘
- 不含 AI 调用、收藏、API 密钥与设置
- 启动时自动检查 GitHub Releases 的 Android 安装包；发现新版本后对 GitHub 直连和三个加速镜像并发测速，选择最快的可用节点下载，校验文件大小与 SHA256 后调起系统安装器
- 右上角「检查更新」可手动触发检查

## 发布 Android 更新

1. 递增 `android/app/build.gradle.kts` 中的 `versionCode` 与 `versionName`；
2. 构建 `gradle assembleRelease`；
3. 将 APK 以 `qidianpansou-android.apk` 上传到 GitHub Release，并把资产 label 设为 `v<versionName>`（应用据此显示新版本号）；
4. 应用安装后通过对比当前 APK 与 Release 资产的 SHA256 判断是否有更新，旧版本打开时会自动检测并提示安装。

## 构建

环境要求：JDK 17、Android SDK（compileSdk 37），Gradle 9.4.1。

```bash
cd android
gradle assembleRelease
```

产物位置：`android/app/build/outputs/apk/release/app-release.apk`。

当前 release 配置使用本地 debug keystore 签名，开启 R8 代码压缩和资源收缩。
