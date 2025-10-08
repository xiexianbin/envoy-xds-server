# evnoy

使用 Go 开发 Envoy 的 xDS 服务实现配置注入

## 功能

- [x] 完整的 xDS 服务：支持 CDS、EDS、RDS、LDS
- [x] 动态配置注入：支持运行时配置更新
- [x] 节点管理：支持多 Envoy 节点
- [x] 配置缓存：高效的配置缓存机制
- [x] 热更新：无需重启即可更新配置
- [x] 完整的 HTTPS 支持：包括 SNI、TLS 版本、密码套件配置
- [x] 自签发证书生成：支持动态生成和管理证书
- [x] TLS 配置注入：支持将证书配置推送到 Envoy

## 快速开始

```
# 启动不带 TLS 的 xDS 服务器
go run main.go --xds-addr :18000 --node-id test-node

# 启动带 TLS 的 xDS 服务器
go run main.go --xds-addr :18000 --node-id test-node --tls

# 启动 Envoy
# envoy -c envoy.yaml -l debug
cd hack && docker-compose up
```

## 架构

```
flowchart TD
    subgraph XDS服务器核心架构
        A[服务器初始化] --> B[XDS服务器实现]
        B --> C[资源管理]
        B --> D[发现服务]
        B --> E[缓存管理]
    end

    subgraph 配置发现流程
        F[客户端请求] --> G[ADS服务]
        G --> H[LDS服务]
        G --> I[RDS服务]
        G --> J[CDS服务]
        G --> K[EDS服务]
        G --> L[SDS服务]
    end

    subgraph 资源类型管理
        M[监听器配置] --> N[路由配置]
        N --> O[集群配置]
        O --> P[端点配置]
        P --> Q[密钥配置]
    end

    subgraph 客户端通信流程
        R[gRPC流] --> S[发现请求]
        S --> T[配置响应]
        T --> U[更新通知]
    end

    A --> F
    C --> M
    D --> G
    E --> T
    F --> R
    M --> H
    N --> I
    O --> J
    P --> K
    Q --> L
    T --> U
```
