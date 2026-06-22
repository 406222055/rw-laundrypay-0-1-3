# 商用洗涤收送计价全栈 Web 系统

本项目用于商用洗涤门店或中央洗涤工厂的收送订单计价。当前版本围绕最小闭环交付：创建收送订单、按洗涤项目和距离自动计价、推进订单状态、刷新后回显订单与处理记录。

## 目录结构

```text
rw-laundrypay/
  frontend/        前端页面、样式和交互脚本
  backend/         Go 后端服务、JSON 数据文件和 SQL 脚本
```

## 启动方式

进入后端目录构建并启动：

```powershell
cd D:\project\rw-laundrypay\backend
go build -ldflags='-H windowsgui' -o backend.exe .
.\backend.exe
```

浏览器访问：

```text
http://127.0.0.1:3318
```

## 主要功能

- 新建洗涤收送订单，填写客户、电话、地址、距离、付款方式和洗涤项目。
- 根据项目单价、基础收送费、超距费用和加急费用计算应收金额。
- 后端重新校验项目、数量、地址、距离和付款方式，实际金额以后端返回为准。
- 订单状态按 `待收件 -> 已收件 -> 洗涤中 -> 待配送 -> 已完成` 推进，待收件和已收件可取消。
- 订单保存到 `backend/data/orders.json`，服务重启或页面刷新后可继续查看。
- `backend/schema.sql` 提供数据库表结构、索引、约束和价格项目初始化数据。

## 接口

- `GET /api/rules`：获取价格项目和收送计价规则。
- `GET /api/orders`：查询全部订单。
- `GET /api/orders?status=待收件`：按状态筛选订单。
- `POST /api/orders`：创建订单。
- `PATCH /api/orders/{id}/status`：更新订单状态。

## 注意事项

- 当前使用 JSON 文件持久化，适合本地演示和最小业务闭环验证。
- 自动化接口验证建议使用 ASCII 测试数据，避免 PowerShell 控制台编码影响请求体。
- 如需接入真实数据库，可按 `backend/schema.sql` 建表，再将 `Store` 的读写替换为数据库访问。
