# Cookie 实测记录

2026-12-30，Windows，Go 1.25.1。使用一个 UP 主账号的网页 Cookie，未配置开发者 Key。自检执行 `go run ./cmd/upkit`，只记录状态，不保存账号、商品、订单、收益或视频响应正文。

| 模块 | 返回非空结果 | 成功但为空 | 失败 |
| --- | ---: | ---: | ---: |
| 账号 | 1 | 0 | 0 |
| 视频 | 10 | 0 | 0 |
| 创作中心 | 21 | 2 | 0 |
| 橱窗和选品 | 7 | 3 | 0 |
| 商家后台 | 3 | 4 | 0 |
| 合计 | 42 | 9 | 0 |

这是 **51 项 SDK 方法检查**。部分方法复用同一路径或会额外请求签名参数。`OK` 表示返回非空对象或列表，不能据此判断对象内每项指标都有值。`EMPTY` 表示返回空对象、空数组、空值，或本次检查的商品、订单等列表为空。其他账号可能因稿件、合集、商品或权限不同而改变检查项数和返回状态。

## 直播中心

单独执行 `go run ./cmd/upkit -live`，共 7 项，6 项有数据，1 项为空，0 项失败。登录、通过 UID 获取房间及详情、公告、开播设置、分区、历史封面都返回了数据，标签列表为空。`go run ./cmd/live -title "预览验证"` 已在登录状态下预览，未提交。

修改标题、上传和提交主封面、简介、公告、标签、切换分区、开停播和推流信息只在本地 HTTP 测试中验证了请求和响应处理。测试覆盖封面尺寸、审核提交失败后保留上传结果、不同操作的字段隔离、CSRF、签名和推流信息脱敏。未修改线上房间、触发开停播或获取真实推流码。实际写入权限及审核结果仍需在使用时确认。

## 虚拟资料上架实测

以下为首次只读自检之后单独执行的真实写入，不计入上表。

- 首次试上架一件校园学习类目的虚拟成品。上传主图和详情图，分 10 片上传 49,037,230 字节的 ZIP。未同步动态。
- 商家端接受 10 分定价并通过审核。首次创建只传普通库存字段时实际库存为 0。给原 SKU 增加 1 件后，商品列表和详情都返回 1。新建请求已补上库存增量字段。
- 只读命令回查得到审核状态 3、上架状态 1、售价 0.1 元、库存 1，附件有效且允许下载。未登录的买家详情接口也返回售价 0.1 元、库存 1，买家附件列表可见对应 ZIP。
- 后续批量操作先核对本地商品清单、附件 SHA-256、科目及配图。使用 `ReplenishVirtual` 给首件增补 9,998 件并回查库存 9,999。另 25 件逐件调用 `SubmitVirtual` 和 `WaitVirtual` 保存进度，均取得不同商品编号。新建时传入库存增量后，商家端直接显示每件 9,999。个别买家端查询仅返回库存 99，补货依据商家端数据。
- 通过 `cmd/restock` 对多件已上架和审核中商品进行只读检查。批处理方法 `PublishVirtualBatch` 的失败中止、部分回执和补货阈值使用本地 HTTP 测试。未安装常驻任务。
- 未下单或支付，未验证买家付款后实际收货及文件完整性。其他类目的限价和审核以各自后台为准。

## 首次自检返回非空结果的项目

- 登录态校验 `Me`。
- 视频 `Info`、`Stats`、`Pages`、`Tags`、`Related`、`Comments`、`Player`、`PlayURL`、`ByUser`、`Search`。
- 创作中心 `Stats`、`Trend`、`Overview`、`Graph`、`Traffic`、`Fans`、`FanGraph`、`Audience`、`Earnings`、`Performance`、`Danmaku`、`Seasons`、`Section`、`Categories`、`Topics`、`RecommendTags`、`Archives`、`Archive`、`PlayAnalysis`、`Comments`、`Retention`。
- 橱窗和选品 `Account`、`Settings`、`Candidates`、`Info`、`Decoration`、`Categories`、`Search`。另用“鼠标”核对选品搜索，首批 10 件商品名称均包含该关键词。
- 商家后台 `Account`、`Info`、`Registration`。

## 首次自检成功但为空的项目

- 创作中心草稿 `Drafts`、投稿模板 `Templates`。
- 已带货视频 `PromotedVideos`、橱窗商品 `Items`、选品车 `Cart`。
- 商家商品 `Products`、订单列表 `Orders`、带货订单明细 `Commissions`、售后 `AfterSales`。这些接口已通过鉴权，尚未验证实际订单行内容。

## 自检范围以外

- 单独请求预上传接口返回 `OK=1` 和上传节点、分片大小、业务 ID 等字段。未向线上发送视频字节。
- 额外探测的 `/mall-cbp/web/up/auth/query/showcase_manage` 两次返回 `81211100`。该独立权限接口未纳入 SDK。`Showcase().Account` 可读取 `showcase_state`，不能据此推断所有写权限均已开通。
- 旧版 `/x/web-interface/archive/stat` 返回 HTTP 404。现有 `Video().Stats` 经 `/x/web-interface/view` 读取统计，复测成功。
- 订单详情未用真实订单测试。视频封面、视频分片上传、投稿、编辑、回复评论、创建合集、添加合集稿件、选品车增删、橱窗异步上架与结果查询、置顶和移除仅通过本地 HTTP 测试。
- 离线测试还覆盖并发获取 WBI 参数、登录态隔离、跳转拦截、业务错误、重复分页、失败分片停止上传和批量操作部分失败。Windows 默认竞态检测可执行文件在本机启动时返回 `0xc0000139`，使用 `go test -race -ldflags="-linkmode=external" ./...` 通过。
