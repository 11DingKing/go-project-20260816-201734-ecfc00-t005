# 华隆保护站护林巡护调度台账

Go 后端服务，围绕华隆保护站日常巡护与应急处置，实现护林巡护调度台账管理。站长作为调度责任人，向护林员与无人机飞手下发覆盖巡护片区、巡护车与无人机的组合任务单，按责任网格协同作业。

## 业务流程

五条核心流程串联：

1. **任务派发** — 站长创建组合任务单，系统原子检查片区并发占用、无人机/巡护车当日重复预约，冲突时按紧急程度锁定高优先级任务并通知另一方改派。
2. **轨迹上报** — 护林员实时上报 GPS 轨迹，偏离责任网格超过 500 米自动标记偏差并要求附现场说明。
3. **异常事件转派** — 巡护中发现异常事件可转派给其他护林员跟进并记录处置结果。
4. **装备领用与归还** — 装备原子领用/归还，防止重复发放。
5. **月度考核统计** — 汇总任务完成率、偏差数、装备归还率、事件处置率，计算月度考核评分。

## 业务规则

| 规则 | 说明 |
|------|------|
| 高火险期每日巡护 | 每片区每日至少 2 次实地巡护，后台任务定期检查 |
| 轨迹偏差 | 偏离责任网格 >500 米须附现场说明 |
| 无人机起飞审批 | 须提前 2 小时提交空域与天气审批 |
| 资源独占 | 巡护车与无人机当日不得同时被两个任务占用 |
| 终端离线 | 离线 >30 分钟恢复后须在 1 小时内补传轨迹（断点续传） |
| 冲突改派 | 同片区并发或同无人机重复预约，锁定高优先级任务，通知低优先级方改派 |
| 超时升级 | 任务超时未完成自动升级至站长复核 |
| 断网续传 | 断网期间数据在设备上线后断点续传，按序号去重避免丢失 |

## 技术架构

```
cmd/server/main.go              入口，启动 HTTP 服务与后台巡检
internal/domain/                领域模型与状态机（任务、资源、装备、事件）
internal/store/                 线程安全内存持久层，冲突检测与原子资源获取
internal/service/               应用编排（派发、轨迹、装备、事件、考核）
internal/worker/                后台任务（超时升级、高火险合规检查）
internal/transport/             HTTP 接入层
```

## 快速启动

### 本地运行

```bash
go run ./cmd/server
# 服务监听 http://localhost:52976
```

### Docker 构建

```bash
docker build -t hualong-forest-patrol .
docker run -p 52976:52976 hualong-forest-patrol
```

### 多架构构建（amd64 + arm64）

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t hualong-forest-patrol .
```

## 主要接口

| 方法 | 路径 | 说明 |
|------|------|------|
| GET  | `/api/v1/health` | 健康检查 |
| POST | `/api/v1/tasks` | 创建并派发任务 |
| GET  | `/api/v1/tasks/{id}` | 查询任务详情 |
| POST | `/api/v1/tasks/{id}/start` | 开始巡护 |
| POST | `/api/v1/tasks/{id}/complete` | 完成巡护 |
| POST | `/api/v1/tasks/{id}/cancel` | 取消任务 |
| POST | `/api/v1/tasks/{id}/review` | 站长复核（超时升级） |
| POST | `/api/v1/tasks/{id}/deviation` | 提交偏差现场说明 |
| POST | `/api/v1/trajectory` | 上报轨迹 |
| POST | `/api/v1/trajectory/batch` | 断点续传批量补传轨迹 |
| POST | `/api/v1/events` | 上报异常事件 |
| POST | `/api/v1/events/{id}/reassign` | 转派事件 |
| POST | `/api/v1/events/{id}/resolve` | 处置事件 |
| POST | `/api/v1/equipment/issue` | 装备领用 |
| POST | `/api/v1/equipment/return` | 装备归还 |
| GET  | `/api/v1/assessment` | 月度考核统计 |
| GET  | `/api/v1/fire-risk` | 高火险期巡护合规检查 |

### 派发任务示例

```bash
curl -X POST http://localhost:52976/api/v1/tasks \
  -H 'Content-Type: application/json' \
  -d '{
    "area_id": "area-north",
    "grid_id": "grid-n1",
    "type": "ground",
    "priority": "normal",
    "ranger_id": "ranger-1",
    "deadline": "2026-08-16T20:00:00Z"
  }'
```

### 无人机任务示例（含提前 2 小时审批）

```bash
curl -X POST http://localhost:52976/api/v1/tasks \
  -H 'Content-Type: application/json' \
  -d '{
    "area_id": "area-north",
    "grid_id": "grid-n1",
    "type": "drone",
    "priority": "high",
    "drone_id": "drone-1",
    "pilot_id": "pilot-1",
    "flight_approval": {
      "submitted_at": "2026-08-16T10:00:00Z",
      "airspace_clear": true,
      "weather_clear": true
    }
  }'
```

## 配置

通过环境变量配置：

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `PORT` | `52976` | 服务监听端口 |
| `HIGH_FIRE_RISK` | `true` | 是否处于高火险期 |

## 测试

```bash
go test -timeout=120s -count=1 ./...
```

测试覆盖正常路径、错误路径、状态迁移、并发冲突、断点续传和失败恢复，不依赖外部服务。

## 端口

服务默认监听 **52976** 端口。
