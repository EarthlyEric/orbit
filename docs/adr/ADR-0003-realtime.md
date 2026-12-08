# ADR-0003：HTTPS 位置 ingest + WebSocket Fan-out

- **狀態**：Accepted
- **決策**：裝置透過 HTTPS POST 上報位置以支援去重/重送；已授權朋友透過 WebSocket 接收位置通知，掉線後 REST snapshot。
- **脈絡**：背景網路/省電不保證長時間連線；WS 不能取代持久化與授權。
- **結果**：需要 `client_event_id` 去重、revision 送出前檢查、事件版本化、重連清理與資料新鮮度顯示。
- **不採用**：只用 WS 上報、未經授權的全帳號位置 broadcast、絕對秒級更新承諾。
