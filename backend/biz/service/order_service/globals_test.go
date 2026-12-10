package order_service

// 本包的测试**不要**在结束时 globals.Close()（defer 或 t.Cleanup 都不要）。
//
// globals.Init 是幂等的（sync.Once），整个测试进程共用一份连接；而下单、付款会触发开通，
// 开通任务由 service_instance_service.kickTask 在后台协程里执行、直接用 globals.DB.Pool。
// 测试一结束就 Close，globals.DB 被置空，还在跑的后台协程当场空指针 panic，整个包失败
// （集成线上抓到过调用栈：kickTask → runProvisionTask → productAutoProvision → ProductRepo.FindByID）。
// 以前每个测试都 defer globals.Close()、下一个再 Init，靠的是后台协程碰巧先跑完。
