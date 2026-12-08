# ADR-0002：單向、明確授權的定位共享

- **狀態**：Accepted
- **決策**：Friendship 不等於分享；`owner → viewer` grant 逐人啟用、隨時撤銷；Admin 無預設座標權。
- **脈絡**：精確座標與歷史屬極敏感資料，原畫面僅能提供功能參考，不代表監控權。
- **實作結果**：REST、WebSocket、Cache、歷史、電子圍欄與 SOS 均需同一政策引擎；revision + outbox 防撤銷競態；測試為 Release Gate。
- **替代方案否決**：接受好友即雙向共享、管理員位置總覽、允許遠端強制開啟定位。
