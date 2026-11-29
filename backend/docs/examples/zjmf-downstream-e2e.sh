#!/bin/bash
# 用本地 docker 魔方 10.4.6（scratchpad/zjmf-docker，容器 zjmf-test-web-1 / zjmf-test-db-1）当真下游，
# 打本地 smart /zjmf 兼容层（含 RSA 回推）。依赖：docker、jq、openssl；本地 smart 在 :3002，PG 容器 backend-template-postgres。
# 跑完再在 smart 库里改 service_instances.status / expires_at，观察 idcsmart_host 跟着变（见 docs/zjmf-supplier-facade.md §6.2）。
BASE=${ZJMF_BASE:-http://localhost:8090}          # 下游魔方（宿主机视角）
UP=${SMART_URL:-http://172.19.0.1:3002/zjmf}        # 上游 = 本地 smart（容器网络视角，compose 网关 + 后端端口）
API_KEY_ID=${API_KEY_ID:-1}                        # 本地 demo 代理商的 api_keys.id
KEYDIR=${KEYDIR:-/tmp}; cd $KEYDIR
TYPE=${TYPE:-default}                              # default = 魔方 v10 面（RSA 回推）；finance = 老财务面（md5 签名回推）
SNAME=Smart; [ "$TYPE" = finance ] && SNAME=Smart-Fin
PG="docker exec backend-template-postgres psql -U backend -d backend_template -Atc"
MY="docker exec zjmf-test-db-1 sh -c"
my() { $MY "mysql -uroot -p\"\$MYSQL_ROOT_PASSWORD\" zjmf -N -e \"$1\"" 2>&1 | grep -v Warning; }
say() { echo; echo "### $*"; }
SECRET=$($PG "SELECT secret FROM api_keys WHERE id=$API_KEY_ID")
export no_proxy=localhost,127.0.0.1 NO_PROXY=localhost,127.0.0.1

if [ "$TYPE" = finance ]; then
  PRIV=unused   # 老财务面不用 RSA，魔方要求 secret 非空
else
  say "RSA 密钥对（openssl 4096）→ 公钥进 api_keys.zjmf_public_key"
  [ -f zjmf_push.key ] || openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:4096 -out zjmf_push.key 2>/dev/null
  openssl pkey -in zjmf_push.key -pubout -out zjmf_push.pub
  PUB=$(cat zjmf_push.pub); PRIV=$(cat zjmf_push.key)
  $PG "UPDATE api_keys SET zjmf_public_key = \$\$${PUB}\$\$, zjmf_key_created_at = NOW() WHERE id=$API_KEY_ID" >/dev/null && echo pubkey saved
fi

say "下游管理员登录"
A=$(curl -s -X POST $BASE/admin/v1/login -d "name=admin&password=Admin123456&remember_password=0"); echo "${A:0:160}"
AJ=$(echo "$A" | jq -r .data.jwt); AH="Authorization: Bearer $AJ"

say "新增供应商（会顺手拉一次我们的 /api/v1/product）"
SID=$(my "SELECT id FROM idcsmart_supplier WHERE name='$SNAME' LIMIT 1")
if [ -z "$SID" ]; then
  R=$(curl -s -X POST $BASE/admin/v1/supplier -H "$AH" --data-urlencode type=$TYPE --data-urlencode name=$SNAME --data-urlencode "url=$UP" --data-urlencode username=demo --data-urlencode "token=$SECRET" --data-urlencode "secret=$PRIV" -d auto_update_rate=0 -d rate=1); echo "${R:0:200}"
  SID=$(my "SELECT id FROM idcsmart_supplier WHERE name='$SNAME' LIMIT 1")
else
  curl -s -X PUT $BASE/admin/v1/supplier/$SID -H "$AH" --data-urlencode type=$TYPE --data-urlencode name=$SNAME --data-urlencode "url=$UP" --data-urlencode username=demo --data-urlencode "token=$SECRET" --data-urlencode "secret=$PRIV" -d auto_update_rate=0 -d rate=1 | head -c 200; echo
fi
echo "supplier id=$SID"; curl -s "$BASE/admin/v1/supplier/$SID/product" -H "$AH" | head -c 300; echo

say "导入上游商品 1"
PID=$(my "SELECT product_id FROM idcsmart_upstream_product WHERE supplier_id=$SID AND upstream_product_id=1 LIMIT 1")
if [ -z "$PID" ]; then
  R=$(curl -s -X POST $BASE/admin/v1/upstream/product -H "$AH" -d "supplier_id=$SID&upstream_product_id=1&name=$SNAME-ECS&profit_type=1&profit_percent=0&auto_setup=1&certification=0&product_group_id=4&renew_profit_type=1&renew_profit_percent=0&upgrade_profit_type=1&upgrade_profit_percent=0&description=e2e"); echo "${R:0:300}"
  PID=$(my "SELECT product_id FROM idcsmart_upstream_product WHERE supplier_id=$SID AND upstream_product_id=1 LIMIT 1")
fi
echo "local product id=$PID"; my "SELECT id,name,price,cycle,pay_type,hidden FROM idcsmart_product WHERE id=$PID"

say "客户登录 + 下单 + 余额支付"
ENC=$(docker exec zjmf-test-web-1 php -r 'echo base64_encode(openssl_encrypt($argv[1],"AES-128-CBC","idcsmart.finance",OPENSSL_RAW_DATA,"9311019310287172"));' -- "Buyer123456")
L=$(curl -s -X POST $BASE/console/v1/login --data-urlencode type=password --data-urlencode account=buyer@test.local --data-urlencode "password=$ENC" -d remember_password=0); JWT=$(echo "$L" | jq -r .data.jwt); H="Authorization: Bearer $JWT"
curl -s -X DELETE $BASE/console/v1/cart -H "$H" >/dev/null
C=$(curl -s -X POST $BASE/console/v1/cart -H "$H" -d "product_id=$PID&qty=1&config_options[cycle]=monthly"); echo "cart: ${C:0:200}"
ST=$(curl -s -X POST $BASE/console/v1/cart/settle -H "$H" -d "positions[0]=0"); echo "settle: ${ST:0:300}"
OID=$(echo "$ST" | jq -r '.data.order_id // .data.id // empty')
P=$(curl -s -X POST $BASE/console/v1/pay -H "$H" -d "id=$OID&gateway=credit"); echo "pay: ${P:0:200}"
HID=$(my "SELECT id FROM idcsmart_host WHERE order_id=$OID ORDER BY id DESC LIMIT 1"); echo "downstream host id=$HID"

say "等下游 cron 调我们开通（最多 120s）"
for i in $(seq 1 24); do
  ST=$(my "SELECT status FROM idcsmart_host WHERE id=$HID"); UH=$(my "SELECT upstream_host_id FROM idcsmart_upstream_host WHERE host_id=$HID")
  echo "  t=$((i*5))s host.status=$ST upstream_host_id=$UH"; [ "$ST" = "Active" ] || [ "$ST" = "Failed" ] && break; sleep 5
done
my "SELECT id, host_id, upstream_host_id, upstream_info FROM idcsmart_upstream_host WHERE host_id=$HID"
echo "--- smart 侧："; $PG "SELECT o.id, o.status, o.extra->'zjmf'->'downstream'->>'downstream_host_id', o.extra->'zjmf'->>'pushed' FROM orders o WHERE o.extra->'zjmf'->'downstream'->>'downstream_host_id' = '$HID' ORDER BY id DESC LIMIT 1"
