# ADR-004：消费方定义小 Repository 接口

- 状态：Proposed
- 日期：2026-12-24

## 背景

共享 `store.Store` 是迁移桥梁，但部分 Service 持有整个 Store，测试和领域边界受影响。

## 决策

只有在隔离测试、存储替换、事务边界或能力收敛确有价值时，才由使用方定义窄接口。旧 Store 可作为 Adapter 实现。逐模块改造，不创建全局巨型 Repository。

## 后果

首个试点建议 Review；随后视收益再评估 Backtest、Portfolio 等模块。
