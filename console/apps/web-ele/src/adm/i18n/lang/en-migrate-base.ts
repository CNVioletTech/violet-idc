/**
 * 2.6.3.4 这一批里，数据迁移页（撤回看详情、确认框、报告里的提醒分类、已取消）、
 * 状态页「通知客户」的说明、内部工单、数据导入的结果、备份传对象存储这几处新加的英文词条。
 * 词表按 glob 加载（admin/kit/i18n.ts）。
 */
export default {
  // ---- 数据迁移：撤回 ----
  "再查一次": "Check again",
  "任务正在执行，不能撤回；要停下来请点「取消」": "The task is running and can't be reverted. To stop it, click \"Cancel\"",
  "现在可以整批撤回。迁移之后只要有了新的充值、订单、续费、工单，就不能撤了": "The whole batch can be reverted now. Once there are new top-ups, orders, renewals or tickets after the migration, it can no longer be reverted",
  "暂时查不出能不能撤回": "Can't tell right now whether it can be reverted",
  "现在不能撤回": "It can't be reverted now",
  "挡住撤回的数据": "Data blocking the revert",
  "条数": "Count",
  "例子": "Examples",
  "这个任务现在不用撤回": "This task doesn't need to be reverted now",
  "现在不能撤回，原因和挡住撤回的数据见详情": "It can't be reverted now. See the details for the reason and the data blocking it",
  "撤回会删掉这次导入新建的客户、余额、机器、订单、工单等，期初余额反向调回；复用已有数据的部分不动。迁移之后有了新的充值、订单、续费、工单时系统会拒绝，不会只删一半。确定撤回？": "Reverting deletes the customers, balances, instances, orders, tickets, etc. created by this import and reverses the opening balances. Reused existing data is left untouched. If there are new top-ups, orders, renewals or tickets after the migration, the system refuses the revert instead of deleting only part of it. Revert?",
  "后来被别的数据用上、留着没删的公共配置": "Shared settings that were later used by other data and were kept",
  // ---- 数据迁移：执行、取消 ----
  "导入后只要还没有新的充值、订单、续费、工单，就能整批撤回；有了就不能撤了。": " After the import, the whole batch can be reverted as long as there are no new top-ups, orders, renewals or tickets; once there are, it can't.",
  "将按预演报告写入正式数据（客户 / 商品 / 实例 / 订单 / 工单，并为客户入期初余额）。": "Production data will be written according to the dry-run report (customers / products / instances / orders / tickets, plus opening balances for customers).",
  "预演报告里有 {v1} 条错误，这些数据不会导入，建议处理完再执行。": "The dry-run report has {v1} errors. That data will not be imported; it is recommended to fix them before running. ",
  "这个任务已经导入过。再执行一次只补还没导入的，已经导入的余额、到期日、状态不会更新。要用最新数据正式割接，请先撤回这次导入，再用最新的备份新建任务重新执行。确定再执行一次？": "This task has already been imported. Running it again only adds what has not been imported yet; balances, due dates and statuses that were already imported are not updated. To cut over with the latest data, revert this import first, then create a new task with the latest backup and run it. Run again?",
  "导入停下以后，已经写入的数据会保留，可以再次执行补齐，也可以撤回。确定取消？": "After the import stops, the data already written is kept. You can run it again to finish, or revert it. Cancel the task?",
  "探测和预演不写正式数据，取消没有影响。确定取消？": "Probing and dry runs don't write production data, so cancelling has no side effects. Cancel the task?",
  "取消任务": "Cancel task",
  "先不取消": "Keep running",
  "取消已发出，手上这一条写完就停": "Cancellation sent. The task stops after the record in progress is written",
  "没有正在执行的任务可以取消，已刷新列表": "No running task to cancel. The list has been refreshed",
  // ---- 数据迁移：报告 ----
  "有 {v1} 位客户的余额、{v2} 台机器的到期日和这份备份不一样，没有更新。正式割接请先撤回，再用最新备份重新执行。": "{v1} customer balances and {v2} instance due dates differ from this backup and were not updated. For the final cutover, revert first, then run again with the latest backup.",
  "预演发现 {v1} 条错误（下面清单里标成 error 的）。这些数据正式执行时不会导入，建议处理完再点执行。": "The dry run found {v1} errors (marked \"error\" in the list below). That data will not be imported in the real run; it is recommended to fix them before running.",
  "有 {v1} 条错误（下面清单里标成 error 的），这些数据没有导入或没有更新。": "There are {v1} errors (marked \"error\" in the list below). That data was not imported or not updated.",
  "共 {v1} 条，其中错误 {v2} 条": "{v1} in total, {v2} errors",
  "清单最多列 500 条，下面是其中 {v1} 条": "The list shows at most 500 entries; {v1} of them are below",
  "只看错误": "Errors only",
  "导出这一类": "Export these",
  "这一类没有可导出的": "Nothing to export here",
  "有 {v1} 位客户的用户名和别人重了，换了名字新建，要通知到本人（筛出来可以导出）": "{v1} customers had a username that was already taken and were created under a new one. They need to be told (filter them to export the list)",
  "用户名改了（要通知客户）": "Username changed (notify the customer)",
  "账号对不上，没有导入": "Account conflict, not imported",
  "被已删除的用户占着，没有导入": "Taken by a deleted user, not imported",
  "对上了别人的子账号，没有导入": "Matches someone else's sub-account, not imported",
  "余额变过，没有更新": "Balance changed, not updated",
  "到期日变过，没有更新": "Due date changed, not updated",
  "沿用了已有账号": "Existing account reused",
  "并到了同一个账号": "Merged into one account",
  "联系方式没写进登录账号": "Contact not saved to the login account",
  "订单没有付款时间": "Orders without a payment time",
  // ---- 状态页、内部工单 ----
  "打开后会通知所有名下有在用机器的客户，不按上面选的受影响组件筛选。站内信人人都有；邮件和短信按已启用的渠道发，短信会产生费用。": "When on, every customer with an active instance is notified, regardless of the affected components selected above. Everyone gets an in-app message; email and SMS go out through the enabled channels, and SMS is charged.",
  "内部": "Internal",
  "这是平台内部单：客户看不到这张工单和里面的回复": "This is an internal ticket: the customer can't see it or the replies in it",
  "将创建一张高优先级回访工单，只有后台看得到，客户看不到。确认？": "A high-priority follow-up ticket will be created. Only admins can see it; the customer can't. Continue?",
  // ---- 数据导入 ----
  "没导入": "Not imported",
  "导入了 {v1} 行，{v2} 行没导入": "{v1} rows imported, {v2} rows not imported",
  "没有导入任何数据": "No data was imported",
  "导入完成": "Import done",
  "认不出是哪几行没导入，已经提交过的行不再重复提交。请照下面的明细核对后重新上传。": "Can't tell which rows were not imported, so the rows already submitted won't be submitted again. Check the details below and upload again.",
  "已经导入的行不会再提交；没导入的行还留在下面，处理好原因可以再点一次「确认导入」。": "Rows already imported won't be submitted again. The rows that were not imported are still listed below; fix the cause and click \"Confirm import\" again.",
  // ---- 备份传对象存储 ----
  "已上传 · 未设私有": "Uploaded · not private",
  "这份备份是旧版本上传的，没有设成私有。请到对象存储控制台，把它删掉或改成「私有」。已经处理过的可以忽略。": "This backup was uploaded by an older version and was not set to private. In your object storage console, delete it or change it to private. Ignore this if you have already done so.",
  "确认删除该备份？对象存储上的那份不会一起删，要到对象存储控制台删。": "Delete this backup? The copy in object storage is not deleted with it; delete that one in your object storage console.",
  "备份里是整站数据，包括客户资料和各种密钥。上传的这份会设成私有，只有登录后台才能下载；请确认这个对象存储账号只有自己人能用。": "A backup contains the whole site's data, including customer details and secrets. The uploaded copy is set to private and can only be downloaded after signing in to the admin console. Make sure only your own people can use this object storage account.",
};
