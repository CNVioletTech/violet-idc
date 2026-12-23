package repo

import "time"

// 客户约了降配、又在到期前续了费：从原到期日起的这几期是按降配后的价付的。本地到期日当场延长，降配等原到期日过了
// 再生效；转售的上游也要到那时候变配以后才续那几期——付款时就全续的话，上游按还没降的高配收这几期的钱。
//
// 记在 service_instances.extra.pending_defer：
//
//	at            原到期日，降配在这一刻生效
//	since         是哪一次约的降配（等于那时的 pending_since）
//	owed_from     从这天起客户付过钱、上游还没续满。没有这一项 = 上游不欠（以前的版本付款时就续满了）
//	upstream_due  已知上游续到了哪天；没有 = 按 owed_from 算
//
// 应用降配、补续上游都在每分钟的到期任务里做（billing_engine.applyDeferredPendingSpecs）；这中间上游先续多少、
// 什么时候续满，见 service_instance_service/held_renew.go。
const pendingDeferKey = "pending_defer"

// DeferPendingSQL 续费那一句 UPDATE 里拼到 extra 后面的一段：约了降配的记下上面的标记，没约的什么都不加。
// oldExpiry 是续费前到期日的占位符，会用到两次。已经有这一次降配的标记的（之前提前续过一次），原到期日、
// 从哪天起欠着上游都是那一次记的，不往后挪。
func DeferPendingSQL(oldExpiry string) string {
	return ` || CASE WHEN extra->'pending_specs' IS NULL THEN '{}'::jsonb ELSE jsonb_build_object('pending_defer', COALESCE(extra->'pending_defer', '{}'::jsonb) || jsonb_build_object(
		'at', CASE WHEN extra->'pending_defer'->'at' IS NOT NULL AND extra->'pending_defer'->>'since' IS NOT DISTINCT FROM extra->>'pending_since'
		           THEN extra->'pending_defer'->'at' ELSE to_jsonb(` + oldExpiry + `::timestamptz) END,
		'since', extra->'pending_since',
		'owed_from', COALESCE(extra->'pending_defer'->'owed_from', to_jsonb(` + oldExpiry + `::timestamptz)))) END`
}

// UpstreamHeldFrom 从哪天起客户付过钱、上游还没续满（见上），以及已知上游续到了哪天；零值 = 没有这回事。
func UpstreamHeldFrom(extra any) (from, due time.Time) {
	m, _ := extra.(map[string]any)
	d, _ := m[pendingDeferKey].(map[string]any)
	at := func(k string) time.Time {
		s, _ := d[k].(string)
		t, _ := time.Parse(time.RFC3339Nano, s)
		return t
	}
	if from, due = at("owed_from"), at("upstream_due"); due.IsZero() {
		due = from
	}
	return from, due
}
