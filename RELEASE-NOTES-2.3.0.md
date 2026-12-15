# Ant Browser 个人版 2.3.0

## 更新内容

- 修复旧式 VMess 节点的非零 `alterId` 在导入、启动和测速时丢失的问题。默认组合使用 sing-box，单独指定 Mihomo 的节点保留原选择。显式选择不兼容的 Xray 时给出错误提示。
- 默认测速改用 Gstatic HTTPS 204，单次请求超时为 15 秒。临时网络错误或服务器错误可重试一次。已有自定义目标继续生效。
- 新增 7 个本机 HTTP 接口，支持代理节点增删改查、按节点或分组测速及同名订阅节点刷新。详见 [API.md](https://github.com/hmtdpetn/ant-browser-personal/blob/v2.3.0/API.md)。
- 代理变更通过 SQLite 事务提交。API 禁止删除仍被实例或代理链引用的节点。代理池打开时可看到后台测速结果。
- Windows 便携版默认使用安装目录下的 `webview` 和 `temp`。控制器启动时清理过期连接器日志，不扫描浏览器实例。修正 Windows 任务栏图标回调的参数类型。

## Windows 安装和升级

新安装请将 Windows amd64 便携包解压到可写的独立目录，再运行 `ant-chrome.exe`。包内含 Xray 和 sing-box，浏览器内核及可选 Mihomo 需另外配置。

从 2.2.0 升级时，请完全退出控制器并备份原安装目录。将压缩包解压到另一个目录，只替换原安装目录中的 `ant-chrome.exe` 即可。保留原来的 `data`、`config.yaml`、`bin`、浏览器内核、扩展和备份。不要用新安装模板覆盖已有配置。

控制器的 WebView2 状态与浏览器实例数据分开存储。新版不自动删除或导入旧版控制器的 AppData 文件。需要沿用旧界面偏好时，退出控制器后，将旧的 `%APPDATA%\ant-chrome.exe\EBWebView` 复制到尚不存在的 `webview\EBWebView`。显式设置的 `WEBVIEW2_USER_DATA_FOLDER` 优先。

如需后台运行，可为当前进程设置 `ANT_BROWSER_START_HIDDEN=1`。本机 HTTP 服务沿用原有的端口和鉴权配置，建议配置独立的 API Key。
