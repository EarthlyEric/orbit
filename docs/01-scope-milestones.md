# 01 — 範圍、里程碑與交付順序

## 實作策略

採「可以跑、可以測、可以部署」的垂直切片；後端授權先於位置畫面。所有里程碑需有 Demo 及自動測試，不得堆積未驗收的畫面。

| 里程碑 | 交付內容 | 最小驗收 |
|---|---|---|
| **M0** Bootstrap | Monorepo、Docker Compose、Caddy、DB migration、CI、Go/Android/Console 空殼、共用 Token、公開 Instance discovery | 一鍵啟動 API、DB、Redis、Console；Android 可編譯；health OK |
| **M1** 帳號/好友/權限 | 登入前自選伺服器、Owner 初始化、Owner/Admin/User、共用帳密 + MFA/step-up、好友分享/撤銷 | 兩帳號互為好友但初始不能互看位置；撤銷可測 |
| **M2** 即時位置 MVP | Android 定位與同意頁、位置提交、速度/最後回報、最新位置、Google Maps SDK 地圖、WS 在線/更新、電量 | 授權好友可看位置及資料時間；非授權得到 403/空資料；失去連線可恢復；地圖第三方資料流需揭露 |
| **M3** 營運最小可用 | 服務健康、帳號/裝置管理、操作稽核、TLS、備份/還原、安全檢查 | 管理員可處理狀態，不可看精確座標；備份可還原 |
| **M4** 歷史與旅程 | 使用者可選開啟歷史、行程摘要與回放、保留清理 | 未啟用歷史時不生成路線紀錄；自助刪除有效 |
| **M5** 地點/通知/SOS | 私人 Places、位置圖標（獨立授權）、Geofences、到離事件、可配置推播、SOS/互動 | 只有經同意的接收者得到事件，推播失敗可觀察 |
| **M6** 完善與強化 | 自架圖磚選項、可靠性、可及性、負載測試、權限滲透測試 | 滿足 NFR 並完成 Android 電量/背景行為測試矩陣 |

## MVP 定義

**MVP = M0–M3**。M4–M6 不能阻塞 MVP。Owner/Admin 僅能依各自 capability 做帳號、裝置、服務管理與稽核，不展示任何人目前在哪裡。

## 角色與權限範圍

| 項目 | Owner | Admin | User |
|---|---:|---:|---:|
| 本人位置及分享、經授權好友位置 | ✓ | ✓ | ✓ |
| 登入 Console / App 管理解鎖（額外 MFA） | ✓ | ✓ | — |
| 服務統計、一般 User 帳號管理 | ✓ | ✓ | — |
| 指派 Admin / Owner 轉移 | ✓ | — | — |
| 高風險設定及備份操作 | ✓ | — | — |
| 去識別化稽核與備份狀態 | ✓ | ✓ | — |
| **未授權精確座標／私人 Place** | — | — | — |

## 主要風險 / 緩解

- Android 裝置省電與廠商系統可造成背景更新延遲：前景型授權服務、正確權限流程、顯示資料新鮮度、排隊重送、實機矩陣測試。
- OSM 公共圖磚服務有使用政策與容量限制：正式自架地圖 style/tile，提供自訂 URL。
- WebSocket 離線與重連：版本化事件、重連後 REST snapshot、伺服器端每次發送前檢查授權。
- 資料敏感：明確 opt-in、短生命週期、保留清理、加密備份、精細授權、稽核。


**v0.4 依賴順序**：M0 discovery → M1 Server profiles / RBAC → M2 Motion display → M3 App 管理區/Console → M5 Place 判定與 icon。先完成 M2 icon 容器與 null 狀態，禁止在 M5 之前假造已進入 Place。
