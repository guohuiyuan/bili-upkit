# bili-upkit

[![License: AGPL-3.0-only](https://img.shields.io/badge/License-AGPL--3.0--only-blue.svg)](LICENSE)

面向 B 站 UP 主的非官方 Go SDK。Go 1.23+，只用标准库。一个客户端对应一个账号，可供多个 goroutine 共用。用网页版 Cookie 访问创作中心、视频、直播中心、悬赏带货小店和商家后台，无需申请开发者 Key。实际可用范围取决于账号已开通的功能。

## 安装

在自己的 Go 模块中运行以下命令。

```sh
go get github.com/guohuiyuan/bili-upkit@latest
```

如需运行仓库自带的自检和补货命令，先下载源码。

```sh
git clone https://github.com/guohuiyuan/bili-upkit.git
cd bili-upkit
```

## 快速验证

在项目目录运行。自检不投稿、不修改商品、不发送评论，不打印接口正文。

```sh
go run ./cmd/upkit -video BV1xx411c7mD
go run ./cmd/upkit -env .env
```

第一条只查公开视频，无需 Cookie。第二条默认读取当前目录的 `.env`，格式见 [.env.example](.env.example)。`BILI_COOKIE` 填完整的 HTTP Cookie 请求头值，保留 `SESSDATA` 的原始编码。写操作需要 `bili_jct`。商家账号另有登录态时，`BILI_SHOP_COOKIE` 可单独传商家后台的完整 Cookie，仅对 `shop.bilibili.com` 生效。

进程设置了 `BILI_COOKIE` 时，SDK 跳过文件，避免混用不同账号。`NewFromEnv("")` 仅读进程环境。SDK 不自动加载或修改全局环境变量。不提交 `.env`，也不要把 Cookie 放进命令行参数、日志或截图。

## 接入 Go 项目

模块路径为 `github.com/guohuiyuan/bili-upkit`，包名为 `upkit`。本地联调可以在调用方的 `go.mod` 加入下面两行，按实际位置调整相对路径。

```go
require github.com/guohuiyuan/bili-upkit v0.0.0
replace github.com/guohuiyuan/bili-upkit => ../bili-upkit
```

```go
package main

import (
    "context"
    "fmt"
    "log"
    "time"

    "github.com/guohuiyuan/bili-upkit"
)

func main() {
    c, err := upkit.NewFromEnv(".env")
    if err != nil { log.Fatal(err) }

    ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
    defer cancel()
    me, err := c.Me(ctx)
    if err != nil { log.Fatal(err) }
    fmt.Println(me.Name)

    page, err := c.Creator().Archives(ctx, upkit.Page{Size: 10})
    if err != nil { log.Fatal(err) }
    if page == nil { return }
    for _, a := range page.Items {
        fmt.Println(a.Archive.BVID, a.Archive.Title, a.Stats.Views)
    }
}
```

已有自己的配置管理时直接调用 `upkit.New(cookie)`。访客模式用 `upkit.New("")`。默认单次 HTTP 超时 60 秒，使用 `WithTimeout` 调整。`WithTransport` 可接入代理或测试服务，传入的传输层能接触登录凭据。

## 接口索引

| 入口 | 主要方法 |
| --- | --- |
| `c.Me` | 校验登录，返回 MID 和昵称 |
| `c.Video()` | `Info`、`Stats`、`Pages`、`Tags`、`Related`、`Player`、`PlayURL`、`Comments`、`ByUser`、`Search`、`Reply` |
| `c.Creator()` 数据 | `Stats`、`Trend`、`Overview`、`Graph`、`Traffic`、`Fans`、`FanGraph`、`Audience`、`Earnings` |
| 稿件和互动 | `Archives`、`WalkArchives`、`Archive`、`Performance`、`Retention`、`PlayAnalysis`、`Comments`、`Danmaku`、`Drafts` |
| 合集和投稿辅助 | `Seasons`、`Section`、`CreateSeason`、`AddEpisodes`、`Categories`、`Templates`、`Topics`、`RecommendTags` |
| 上传和投稿 | `UploadCover`、`UploadFile`、`Upload`、`Submit`、`Edit` |
| `c.Live()` 直播间 | `MyRoom`、`Room`、`RoomByUID`、`PreLive`、`Areas`、`Announcement`、`Tags`、`CoverHistory` |
| 直播间管理 | `SetTitle`、`UploadCover`、`SetCover`、`SetCoverFile`、`SetDescription`、`SetAnnouncement`、`AddTag`、`RemoveTag`、`ChangeArea` |
| 直播控制 | `Start`、`Stop`、`Stream` |
| `c.Showcase()` 悬赏带货 | `Account`、`Settings`、`Info`、`Decoration`、`Categories`、`Search`、`Items`、`Cart`、`Candidates`、`PromotedVideos` |
| 橱窗操作 | `AddToCart`、`RemoveFromCart`、`Publish`、`PublishResult`、`SetPinned`、`Remove` |
| `c.Shop()` 商家后台 | `Account`、`Info`、`Registration`、`Products`、`Orders`、`Order`、`Commissions`、`AfterSales` |
| 虚拟成品和库存 | `VirtualCategory`、`UploadProductImage`、`UploadDeliveryFile`、`SubmitVirtual`、`WaitVirtual`、`PublishVirtualBatch`、`VirtualItem`、`AdjustStock`、`ReplenishVirtual` |

调用 `go doc . CreatorService` 或 `go doc . ShowcaseService` 查看参数。网页接口可能变化。常用返回值使用结构体，动态图表和不同业务类型的原始行用 `upkit.Data`（`json.RawMessage`），可按需用 `json.Unmarshal` 解码。大整数 ID 使用 `int64` 或原始字符串，避免转成 `float64`。

### 报表与归档

`Page{}` 默认从第 1 页取 20 条。`WalkArchives` 逐页取数据、按 AID 去重，回调返回错误即停止。`Creator().Stats` 在新账号没有统计数据时可能返回 `nil, nil`。统计单个视频时，若已有 `Info` 结果可直接读取 `v.Stats`，省一次请求。

```go
err := c.Creator().WalkArchives(ctx, func(item upkit.Audit) error {
    fmt.Println(item.Archive.BVID, item.Archive.State, item.Stats.Views)
    return nil
})
```

视频支持 BV 号、av 号、十进制 aid 和完整视频链接。`Player` 提供字幕轨道、章节等元数据。`PlayURL(ctx, id, 0, 80)` 使用第一个分 P，返回账号有权访问的播放信息。WBI 签名和缓存由客户端管理。

### 直播间标题与主封面

在项目目录运行以下命令，使用 `.env` 中的 `BILI_COOKIE`。可以只传标题或只传封面。不加 `-apply` 时只检查输入并读取直播间状态，不上传图片。

```sh
# 只读自检，不打印直播间内容
go run ./cmd/upkit -live
# 查看当前标题和审核状态
go run ./cmd/live
# 预览本地修改
go run ./cmd/live -title "周末一起写 Go" -cover "./cover.png"
# 实际提交标题和封面
go run ./cmd/live -title "周末一起写 Go" -cover "./cover.png" -apply
```

标题上限为 30 个 UTF-16 编码单元。封面支持 JPEG 或 PNG，文件最大 20 MiB，单边最多 6000 像素。SDK 按比例缩放并补白至 720×540，不裁剪或改写源文件。标题和封面是两次独立提交，前者成功后不会因后者失败而回滚。若图片提交失败，可先查审核状态，再只传 `-cover`。

以下 Go 示例会实际修改当前账号的直播间。单独设置封面时无需传房间号。

```go
func updateRoom(ctx context.Context, c *upkit.Client, title, file string) error {
    live := c.Live()
    room, err := live.MyRoom(ctx)
    if err != nil { return err }
    if err := upkit.ValidateLiveCover(file); err != nil { return err }
    if err := live.SetTitle(ctx, room.RoomID, title); err != nil { return err }
    _, err = live.SetCoverFile(ctx, file)
    return err
}
```

- `Room(ctx, roomID)` 和 `RoomByUID(ctx, uid)` 查询公开信息。`MyRoom(ctx)` 使用当前登录账号，尚未开通直播间时可能返回 `ErrNoLiveRoom`。
- `PreLive(ctx)` 查看开播设置、标题审核 `Audit` 和封面审核 `Cover`。提交成功只表示平台已受理，公开展示内容以审核结果为准。
- `UploadCover(ctx, file)` 只上传图片。将上传返回的 URL 或 `CoverHistory(ctx)` 中的 URL 传给 `SetCover(ctx, link)` 可复用图片。`SetCoverFile` 上传成功但提交失败时会同时返回 URL 和错误。
- `SetDescription(ctx, room.RoomID, text)` 更新简介，`SetAnnouncement(ctx, room.RoomID, room.UID, text)` 更新公告。空字符串会清空原内容。
- `Areas(ctx)` 列出分区，取 `Areas` 子列表中的 ID 作为开播分区或在直播时调用 `ChangeArea(ctx, room.RoomID, areaID)`。
- `Start(ctx, room.RoomID, areaID)` 和 `Stop(ctx, room.RoomID)` 会实际请求开播和停播。请检查返回的 `Status`、`Warning` 和直播间状态。平台要求身份验证时需在[直播中心](https://link.bilibili.com/p/center/index#/my-room/start-live)完成。SDK 不负责传输音视频。
- `Stream(ctx)` 单独获取当前账号的 RTMP 地址和推流码。结构体默认隐藏凭据，切勿单独打印 `Address` 或 `Key`。自检和预览均不调用该接口。

### 小店与选品

`Showcase` 用于 UP 主选品、选品车和空间小店。`Shop` 用于商家自己的店铺、订单和售后。两个模块有不同的商品标识和权限。

```go
goods, err := c.Showcase().Search(ctx, upkit.GoodsQuery{
    Keyword: "鼠标",
    Page: upkit.Page{Number: 1, Size: 10},
})
if err != nil { return err }
if goods != nil {
    for _, g := range goods.Items {
        fmt.Println(g.ItemID, g.Name, g.AfterCouponPrice)
    }
}
```

- `AddToCart` 接收搜索得到的 `Goods`。`RemoveFromCart` 使用 `itemId`。选品前先看 `Settings` 的自动上架配置。
- `Publish` 提交批量上架任务。拿到任务 ID 后调用 `PublishResult`，等待 `Infos` 条数达到提交数并检查各项 `resCode`。轮询应设超时和间隔。批次部分失败时保留结果并返回首个业务错误。
- `SetPinned`、`Remove` 使用橱窗 `Items` 中的 `oneId`。不要用选品车的 `itemId` 替代。
- 商家订单可能含个人信息。自检仅汇总列表状态，未主动查询订单详情。

### 虚拟资料与自动发货

使用商家小店的虚拟成品类目。每件商品一个 SKU，买家付款后由平台提供绑定的附件下载，无需部署订单轮询服务。当前支持 1 至 9 个附件，每个最大 5 GiB，超过 5 MiB 时分片上传。主图和详情图是公开素材，交付文件只放在 `Files` 中。不要把私有附件 ID、任务引用或原始回执写进公开日志。

**以下示例会真实上传、送审，审核通过后自动上架。** 每件售价 10 分，库存 1 件，默认个人使用，不同步动态。主图传 `true` 会等比保留原图并补成正方形。示例使用校园学习类目，其他类目先用 `VirtualCategory` 确认文件格式、属性及限价。价格提醒和强制限价分别读取。

```go
type Material struct { Title, Cover, Detail, ZIP string }

func publish(ctx context.Context, c *upkit.Client, materials []Material) ([]upkit.VirtualReceipt, error) {
    shop := c.Shop()
    var products []upkit.VirtualProduct
    for _, m := range materials {
        cover, err := shop.UploadProductImage(ctx, m.Cover, true)
        if err != nil { return nil, err }
        detail, err := shop.UploadProductImage(ctx, m.Detail, false)
        if err != nil { return nil, err }
        file, err := shop.UploadDeliveryFile(ctx, m.ZIP, nil)
        if err != nil { return nil, err }
        products = append(products, upkit.VirtualProduct{
            CategoryID: upkit.CampusLearning, Title: m.Title,
            Description: "电子资料，付款后下载 ZIP 文件，限个人使用。",
            PriceFen: 10, Stock: 1,
            Images: []string{cover}, Details: []string{detail},
            Files: []upkit.DeliveryFile{*file},
        })
    }
    return shop.PublishVirtualBatch(ctx, products)
}
```

批量方法在送审前检查全批商品和类目，拒绝批内重名。通过后按输入顺序提交，遇错停止。**即使返回错误也要保存已有回执**，已送审的商品不会回滚。有任务但缺商品编号时，用 `WaitVirtual(ctx, receipt.Task)` 继续查询。如果请求中断且没有任务编号，先查商家商品列表，避免重复发布。单件也可分开调用 `SubmitVirtual` 和 `WaitVirtual`。

拿到商品编号只代表提交成功。调用 `shop.VirtualItem(ctx, itemID)` 或执行 `go run ./cmd/upkit -virtual 商品编号` 只读核对。实测审核通过为 `review=3`，已上架为 `status=1`。还要检查库存大于 0、价格正确，且每个附件均有 `effective=true` 和 `downloadStatus=1`。查询的价格单位为元。需要补库存时，`shop.AdjustStock(ctx, itemID, skuID, 1)` 会**增加**一件。调用超时要先查库存和销量，切勿直接重试。

### 按库存余量自动补货

虚拟资料也会扣库存。长期销售可在创建时设置 `Stock: 9999`。对存量商品，`shop.ReplenishVirtual(ctx, itemID, skuID, 100, 9999)` 读取商家实际库存，低于 100 件才补至 9,999 件，返回本次增加的数量。只给审核通过、已上架且附件均有效可下载的虚拟成品补货。买家端的库存数可能与商家后台不同。

命令行工具读取 UTF-8 CSV，必须有 `商品ID` 和 `SKU ID` 两列，可保留其他列。全表校验编号和重复项后才执行。下方编号仅作格式示例。

```csv
科目,商品ID,SKU ID
示例,12345678,4000000000
```

```sh
# 默认只查看指定商品的库存
go run ./cmd/restock -csv products.csv
# 实际补货一次
go run ./cmd/restock -csv products.csv -apply
# 首轮立即检查，随后每隔 6 小时检查一次，Ctrl+C 停止
go run ./cmd/restock -csv products.csv -apply -min 100 -target 9999 -every 6h
```

循环只在进程运行且 Cookie 有效时执行，不安装系统服务。商家接口按增量写入，同一个 SKU 同时只运行一个补货进程。补货时自动跳过审核中和未上架的商品，下一轮会重新检查。遇到 Cookie 失效、库存写入超时等错误会停止，先核实商品状态及库存再恢复。

### 上传与投稿

**下面的代码会实际上传并投稿。** `UploadFile` 和 `Upload` 仅上传素材，`Submit` 才会提交审核。`Edit` 是整稿更新，需要带全所有分 P 和需要保留的设置。

```go
func submit(ctx context.Context, c *upkit.Client, file, coverURL string, tid int) (*upkit.Receipt, error) {
    creator := c.Creator()
    uploaded, err := creator.UploadFile(ctx, file, nil)
    if err != nil { return nil, err }
    return creator.Submit(ctx, upkit.Submission{
        Title: "Go 项目实战", Category: tid, Copyright: 1,
        Tags: []string{"Go", "编程"}, Cover: coverURL,
        Videos: []upkit.SubmissionPart{uploaded.Part("第一讲")},
    })
}
```

`Upload` 接收带长度的 `io.Reader`，按服务端给出的大小顺序发送分片，上传节点只接收临时授权。`UploadCover` 可单独上传 JPEG、PNG 或 WebP 封面。`Submission.Extra` 传额外网页字段。SDK 不自动重试业务写入。网络中断时先核对稿件或商品状态，再决定是否重发。

## 错误与验证

用 `errors.Is` 区分 `ErrLogin`、`ErrCSRF`、`ErrInvalid`、`ErrResponse`，用 `errors.As` 读取 `*upkit.APIError` 的业务码或 `*upkit.HTTPError` 的 HTTP 状态。接口需要额外权限时，先看具体业务码和网页端的开通情况。

```sh
go test ./...
go vet ./...
go build ./...
go test -race -ldflags="-linkmode=external" ./...
```

离线测试使用本地 HTTP 服务和虚构的凭据。最后一条适用于本次验证使用的 Windows / MinGW 环境。线上结果和范围见 [验证记录](VERIFICATION.md)。

## 许可证

本项目采用 [GNU Affero General Public License 第 3 版](LICENSE)（`AGPL-3.0-only`）。

## 参考

接口和工作流参考 [bilibili-skill](https://github.com/guohuiyuan/bilibili-skill)、[bili-open-mcp](https://github.com/3810220770/bili-open-mcp-bilibili-mcp-server)、[bilibili-API-collect](https://github.com/guohuiyuan/bilibili-API-collect)、[biligo](https://github.com/guohuiyuan/biligo)、[bili-creator-report](https://github.com/guohuiyuan/bili-creator-report) 和 [music-lib](https://github.com/guohuiyuan/music-lib)。商家与选品调用按 [商家后台](https://shop.bilibili.com/) 和 [悬赏带货](https://cm.bilibili.com/quests/) 的网页工作流独立实现。SDK 不依赖这些仓库，也不调用需要开放平台应用签名的交易接口。
