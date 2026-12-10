-- 财务这一批（后台改造批次 C：审批中心 / 对账）回滚脚本
--
-- 什么时候用：换回不带审批中心和对账的旧版本二进制之后，想把这一批留下的表和权限点清干净。
-- 不跑也没关系：这批只**新增**了表和权限点，没有改、没有删任何已有的列和数据，
-- 旧版本二进制不认识这些表，会直接忽略它们。
--
-- 注意：
--   1. 先停掉（或换掉）新版本的进程再跑。新版本启动时会按实体清单把表重新建回来。
--   2. 会删掉审批流程配置（每类几步、每步哪些角色）、单据的审批进度、**全部审批记录**、对账历史和差异明细。
--      审批记录是审计依据，删之前如需留档先导出：
--        psql "$APP_DATABASE_URL" -c "\copy approval_records TO 'approval_records.csv' CSV HEADER"
--   3. 退款、提现、支付单、开票申请本身（refunds / withdrawals / payments / fapiao_requests）是老表，
--      这一批没有改它们的结构；审批中心通过 / 驳回时改的状态，就是原接口本来就会改的那些
--      （线下入款驳回改的是支付单的「已关闭」，与超时关闭同一种状态）。
--   4. 换回旧版本时，配成多步、只审了第一步的单据在旧版本里就是普通的待审单据（旧版本只有 1 步）。
--   5. 线下入款被驳回的支付单是「已关闭」（payments.status=3，备注里有驳回原因），回滚不会、也不应该改回待支付：
--      旧版本把它当成普通的已关闭支付单（与超时关闭的一样）。给客户看的驳回原因存在 payments.extra.reject_reason，
--      旧版本不读它，留着无害。
--   6. 「有老查看权限就能进审批中心」只是代码里的放行规则，库里没有对应的数据，不需要回滚。
--   7. 退款单 refunds.extra 里新写的 refund_method（退款方式另存一份）回滚后留着无害：旧版本不读它，
--      仍按 remark 判断。不需要清。
--
-- 用法：psql "$APP_DATABASE_URL" -v ON_ERROR_STOP=1 -f docs/finance_rollback.sql

BEGIN;

DROP TABLE IF EXISTS public.approval_flows;
DROP TABLE IF EXISTS public.approval_progress;
DROP TABLE IF EXISTS public.approval_records;
DROP TABLE IF EXISTS public.reconcile_diffs;
DROP TABLE IF EXISTS public.reconcile_runs;

-- 自动迁移的执行记录（表删了，记录留着会误导排查）
DELETE FROM public.migrations
 WHERE version ~ '_(approval_flows|approval_progress|approval_records|reconcile_diffs|reconcile_runs)$';

-- 接口权限点（与 tools/seed/seedmenu/zz_finance.go 一致），以及角色快照里对它们的引用
CREATE TEMP TABLE _fin_auth (authority text PRIMARY KEY) ON COMMIT DROP;
INSERT INTO _fin_auth VALUES
  ('admin:approvals:get'), ('admin:approvals:::get'), ('admin:approvals:::approve:post'),
  ('admin:approvals:::reject:post'), ('admin:approval-records:get'),
  ('admin:approval-flows:get'), ('admin:approval-flows::put'),
  ('admin:reconcile:runs:post'), ('admin:reconcile:runs:get'),
  ('admin:reconcile:runs::get'), ('admin:reconcile:runs::diffs:get');

UPDATE public.roles r
   SET menu = COALESCE((SELECT jsonb_agg(e) FROM jsonb_array_elements(r.menu) e
                         WHERE COALESCE(e->>'authority', '') NOT IN (SELECT authority FROM _fin_auth)), '[]'::jsonb),
       updated_at = NOW()
 WHERE jsonb_typeof(r.menu) = 'array'
   AND EXISTS (SELECT 1 FROM jsonb_array_elements(r.menu) e WHERE e->>'authority' IN (SELECT authority FROM _fin_auth));
DELETE FROM public.menus WHERE menu_type = 1 AND authority IN (SELECT authority FROM _fin_auth);

COMMIT;
