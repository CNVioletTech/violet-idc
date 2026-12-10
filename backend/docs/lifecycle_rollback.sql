-- 生命周期同步（暂停 / 解除暂停 / 退订 / 变配 / 续费同步落任务重试）回滚前必须做的一步
--
-- 什么时候用：要把二进制换回不带「生命周期同步修复」的旧版本（任何没有 lifecycle_sync.go 的版本）。
-- 顺序：**先停掉新版本的进程 → 跑这个脚本 → 再启动旧版本**。旧版本一启动就会认领到期任务，晚了就来不及。
--
-- 为什么要做：
--   - 旧版本的任务执行器拿到暂停 / 解除暂停任务就直接下发，不核对本地状态。一条暂停任务正在重试时回滚，
--     之后客户付清欠费、本地恢复运行，渠道或上游恢复后旧执行器照样执行那条暂停：客户付了钱的机器
--     在上游被停掉，本地却显示运行中。
--   - 旧版本也不认「变配被更新的变配取代」：两条变配都没做完时，旧执行器可能先做新的、再做旧的，
--     把上游改回旧规格。
--   - 正在执行（running）的任务在新进程停掉后就是残留，旧版本会在 12 分钟后把它放回队列再执行，所以一起作废。
--   退订、续费同步、开通任务交给旧执行器继续跑没问题，不动。
--
-- 用法：psql "$APP_DATABASE_URL" -v ON_ERROR_STOP=1 -f docs/lifecycle_rollback.sql
-- 可以重复跑；作废的任务在开通任务页里显示为「已取消」，原因写着「回滚前作废」。

BEGIN;

-- 1. 还没做完的暂停 / 解除暂停：作废（回滚后由旧代码按本地状态重新下发，或人工核对）
UPDATE public.provision_tasks
   SET status = 'cancelled', last_error = '回滚前作废：旧版本执行器不核对本地状态，暂停 / 解除暂停可能乱序',
       finished_at = NOW(), locked_by = '', updated_at = NOW()
 WHERE verb IN ('suspend', 'unsuspend')
   AND status IN ('queued', 'running', 'failed');

-- 2. 已经被更新的变配取代、还没做完的旧变配：作废（新的那条排队时已带上它的规格）
UPDATE public.provision_tasks t
   SET status = 'cancelled', last_error = '回滚前作废：已有更新的变配任务，旧版本执行器可能乱序',
       finished_at = NOW(), locked_by = '', updated_at = NOW()
 WHERE t.verb = 'changeplan'
   AND t.status IN ('queued', 'running', 'failed')
   AND EXISTS (SELECT 1 FROM public.provision_tasks n
                WHERE n.service_instance_id = t.service_instance_id AND n.verb = 'changeplan'
                  AND n.id > t.id AND n.status <> 'cancelled');

COMMIT;
