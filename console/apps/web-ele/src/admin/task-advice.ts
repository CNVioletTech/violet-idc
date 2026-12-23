import { t } from '#/admin/kit/i18n';

/**
 * 开通任务详情里的白话说明：这条任务没做成意味着什么、管理员该怎么办。
 * 依据 smart 仓库 docs/delivery-frontend-api.md 4.4、4.5（「管理员怎么处理待人工的这几种任务」；
 * 续费同步按 8b780a9：先读上游到期日，够了不续，不够只续差的期数，重试也是先读再续）。
 *
 * 只对失败的任务（重试中、待人工、已关闭）给后果和办法；排队、执行中、已完成、已取消的不给
 * （已取消的原因后端写在 last_error 里，页面原样显示）。
 */
export interface TaskLike {
  auto_requeued_at?: string;
  channel_unavailable?: boolean;
  request?: unknown;
  result?: unknown;
  stage: string;
  trigger?: string;
  upstream_called?: boolean;
  verb: string;
}

export interface TaskAdvice {
  /** 怎么办 */
  action: string;
  /**
   * 要单独醒目提示的一句（红色）：续费同步「在上游手工续过之后一定要关闭」；
   * 历史退订失败「一定要先到上游核对再重试或关闭」
   */
  closeReminder?: string;
  /** 没做成意味着什么 */
  consequence: string;
  /**
   * 续费同步转「待人工」的几种情况（对接说明 4.5「续费同步：先看上游到期日，不够才续」）：
   * 待人工的续费同步列出来，具体是哪一种看失败原因
   */
  manualCases?: string[];
  /** 另外要提醒的几句（渠道用不了、上游未执行、系统自动重排过） */
  notes: string[];
}

/** 机器开出来以后替客户对上游做的几件事（对接说明 4.5，加上过户改归属），任务上记着「发没发到过上游」 */
export const LIFECYCLE_VERBS = new Set([
  'changeplan',
  'renew',
  'suspend',
  'terminate',
  'transfer',
  'unsuspend',
]);

const FAILED_STAGES = new Set(['closed', 'manual', 'retrying']);

/**
 * 历史退订失败：升级前留下的「退订后上游释放失败」标记转成的退订任务（触发来源 legacy_terminate_flag）。
 * 打标超过 7 天的不自动执行（result.stale_legacy_flag），直接是待人工（对接说明 4.5）。
 */
export function isLegacyTerminate(task: TaskLike): boolean {
  return task.verb === 'terminate' && task.trigger === 'legacy_terminate_flag';
}
export function isStaleLegacy(task: TaskLike): boolean {
  const r = (task.result ?? {}) as Record<string, unknown>;
  return isLegacyTerminate(task) && r.stale_legacy_flag === true;
}

/**
 * 续费同步的结果（result.renew，后端 8b780a9 起）：先读上游这台机器的到期日，跟本地续费后的到期比，
 * 不够才续、只续差的期数。upstream_before 上游原到期、periods 这次续了几期（0 = 不用续）、
 * upstream_after 续完重读到的上游到期、no_expiry 上游不按到期管。没有这一项（老任务、没走到这一步）返回空数组。
 */
export function renewSummary(task: TaskLike): string[] {
  if (task.verb !== 'renew') return [];
  const r = ((task.result ?? {}) as Record<string, unknown>).renew as
    | Record<string, unknown>
    | undefined;
  if (!r || typeof r !== 'object') return [];
  if (r.no_expiry === true) {
    return [t('上游这台机器不按到期日管（没有到期日），不用在上游续。')];
  }
  const before = upstreamTime(r.upstream_before);
  const after = upstreamTime(r.upstream_after);
  const periods = typeof r.periods === 'number' ? r.periods : 0;
  // 续到一半停下（机器终止了、上游没跟上……）：periods 是已经续上的期数，stopped_at 是停在第几期
  const why = String(r.stop_reason ?? '') || t('原因未知');
  let stopped = '';
  if (typeof r.stopped_at === 'number' && r.stopped_at > 0) {
    stopped =
      periods === 0
        ? t('一期都没续就停下了：{v1}', { v1: why })
        : t('续到第 {v1} 期时停下，前 {v2} 期已续上：{v3}', {
            v1: r.stopped_at,
            v2: periods,
            v3: why,
          });
  }
  if (stopped && periods === 0) return [stopped];
  if (periods === 0) {
    return [
      before
        ? t(
            '上游原到期 {v1}，已经够本地续费后的到期，这次没在上游续（没花上游的钱）。',
            { v1: before },
          )
        : t('上游已经够了，这次没在上游续（没花上游的钱）。'),
    ];
  }
  return [
    before && after
      ? t('上游原到期 {v1}，这次在上游续了 {v2} 期，续完上游到期 {v3}。', {
          v1: before,
          v2: periods,
          v3: after,
        })
      : t('这次在上游续了 {v1} 期。', { v1: periods }),
    ...(stopped ? [stopped] : []),
  ];
}

/** 上游到期时间（RFC3339）显示到分钟；不是东八区的带上时区 */
function upstreamTime(v: unknown): string {
  if (typeof v !== 'string' || !v) return '';
  const m =
    /^(\d{4}-\d{2}-\d{2})T(\d{2}:\d{2})(?::\d{2}(?:\.\d+)?)?(Z|[+-]\d{2}:\d{2})?$/.exec(
      v,
    );
  if (!m) return v;
  const zone = m[3] === 'Z' ? 'UTC' : m[3];
  return `${m[1]} ${m[2]}${zone && zone !== '+08:00' ? ` (${zone})` : ''}`;
}

/** 续费同步转待人工的几种情况（不自动重试、也不盲续），对接说明 4.5 */
const RENEW_MANUAL_CASES = [
  '读不到上游到期日：上游接口通，但没有到期日字段，或者格式认不出（接入点的「上游时区」填得认不出也算）；',
  '上游到期日晚得离谱：比本地这次续费后的到期还晚 36 个月以上，多半是单位、格式读错了，不能当成「上游已经够了」；',
  '上游到期日早得离谱：比本地这次续费前的到期还早 12 个月以上，多半是读错了，或者上游早就停了；',
  '要续的太多：一次要在上游续超过 60 期（上游一期很短，比如按小时、按天）；',
  '续完到期日没变：在上游续了一期，等了约 10 秒重读到期日还是没往后走（付款没生效，或者上游迟迟不更新），接着续会白续；或者续到比预计多一期还不够。',
];

/** 续费同步：本地续费前的到期日（上游多半同一天到期，就是最后期限），只取日期 */
export function renewDeadline(task: TaskLike): string {
  const req = (task.request ?? {}) as Record<string, unknown>;
  const v = typeof req.prev_expires_at === 'string' ? req.prev_expires_at : '';
  return v.slice(0, 10);
}

function base(task: TaskLike): { action: string; consequence: string } {
  if (isLegacyTerminate(task)) {
    return {
      action: t(
        '先到上游核对这台机器还在不在、是不是这个实例的：确实是它、还在，就点「手动重试」去释放；已经不在了或者不是它，点「关闭」并写明原因（关闭会清掉实例的「终止失败」标记）。',
      ),
      consequence: t(
        '这台机器当初退订时上游报了错（升级前留下的「退订失败」标记），本地早已终止，上游的机器可能还在运行、还在计费。',
      ),
    };
  }
  switch (task.verb) {
    case 'changeplan': {
      return {
        action: t(
          '修好渠道后点「手动重试」；或者在上游手工改好配置后关闭这条任务，原因写明。',
        ),
        consequence: t(
          '本地已经按新配置计费，但上游机器还是原来的配置，客户实际用到的和付了钱的不一样。',
        ),
      };
    }
    case 'provision': {
      return {
        action: t(
          '修好开通渠道后点「手动重试」；或者在上游手工开好、在实例详情里激活并补上信息后，关闭这条任务。',
        ),
        consequence: t(
          '客户已经付了钱，但机器还没在上游开出来，客户现在用不了。',
        ),
      };
    }
    case 'renew': {
      const day = renewDeadline(task);
      return {
        action: t(
          '修好渠道或到上游核对后点「手动重试」（续费同步不会自动重排：续费会花上游余额，要人看过再点）：重试会先读上游到期日，已经够了就不续，不够只补差的期数，不会重复续。也可以去上游手工续费，续好后关闭这条任务。',
        ),
        consequence: day
          ? t(
              '本地已经续费，但上游没续上：上游的机器可能在 {v1} 到期停机，请在这之前处理。',
              { v1: day },
            )
          : t(
              '本地已经续费，但上游没续上：上游的机器可能按原来的到期日停机，请尽快处理。',
            ),
      };
    }
    case 'suspend': {
      return {
        action: t(
          '修好渠道后点「手动重试」；或者在上游手工停机后关闭这条任务，原因写明。',
        ),
        consequence: t(
          '本地已经暂停，但上游机器可能还在运行，客户可能还在继续使用。',
        ),
      };
    }
    case 'sync': {
      return {
        action: t('确认渠道能连上后点「手动重试」。'),
        consequence: t(
          '实例的 IP、登录信息等没从上游取回来，客户在控制台看到的可能不全。',
        ),
      };
    }
    case 'terminate': {
      return {
        action: t(
          '修好渠道后点「手动重试」；或者在上游手工删除机器后关闭这条任务（关闭会清掉实例的「终止失败」标记）。',
        ),
        consequence: t(
          '本地已经终止，但上游机器可能还在运行、还在计费（上游会继续扣我们的钱）。',
        ),
      };
    }
    case 'transfer': {
      return {
        action: t(
          '按失败原因到上游改好归属，再关闭这条任务，关闭以后客户才能重新打开上游面板；或者修好渠道后点「手动重试」。',
        ),
        consequence: t(
          '机器已经归新客户了，但上游还挂在原来的客户名下；改好之前，这两个客户都打不开上游面板。',
        ),
      };
    }
    case 'unsuspend': {
      return {
        action: t(
          '修好渠道后点「手动重试」；或者在上游手工开机后关闭这条任务，原因写明。',
        ),
        consequence: t(
          '本地已经恢复，但上游机器可能还停着，客户付了钱却用不了，请尽快处理。',
        ),
      };
    }
    default: {
      return {
        action: t('处理后点「手动重试」，或者写明原因关闭这条任务。'),
        consequence: t('这一步没在上游做成。'),
      };
    }
  }
}

/** 失败的任务给后果和办法；不是失败的返回 null（续费同步的「一定要关闭」照样给） */
export function taskAdvice(task: TaskLike): null | TaskAdvice {
  const notes: string[] = [];
  if (task.channel_unavailable) {
    notes.push(
      t(
        '这次没发到上游：开通渠道用不了（插件没启用、接入点停用或不存在）。修好渠道（启用插件或接入点，或者在实例详情把主机行改到能用的接入点）后点「手动重试」即可。',
      ),
    );
  }
  // 历史退订失败：升级前已经发到过上游（报了错），新任务没发过不等于上游没动过，不写「上游未执行」
  if (
    LIFECYCLE_VERBS.has(task.verb) &&
    task.upstream_called === false &&
    !isLegacyTerminate(task)
  ) {
    notes.push(t('上游未执行：这条任务一直没发到过上游。'));
  }
  if (task.auto_requeued_at) {
    notes.push(
      t('系统在 {v1} 渠道恢复后自动重排过一次；再失败只能手动重试。', {
        v1: task.auto_requeued_at,
      }),
    );
  }
  if (isStaleLegacy(task)) {
    notes.push(
      t(
        '这个标记打了超过 7 天，系统不会自动执行这条任务，等你核对后手动处理。',
      ),
    );
  }
  // 续费同步：还没了结的（排队、执行中、重试中、待人工）才提醒；已完成、已取消、已关闭的不用再关
  const renewOpen =
    task.verb === 'renew' &&
    !['cancelled', 'closed', 'succeeded'].includes(task.stage);
  const closeReminder = renewOpen
    ? t(
        '在上游手工续过之后，一定要关闭这条任务。重试会先读上游到期日、够了就不续，不会白续一期；但不关的话它会一直挂在待人工里。',
      )
    : isLegacyTerminate(task)
      ? t(
          '一定要先到上游核对再重试或关闭：过了这么久，这台机器的编号可能已经被别的机器用了，直接重试可能删掉别人的机器。',
        )
      : undefined;
  if (!FAILED_STAGES.has(task.stage)) {
    // 排队、执行中、已完成、已取消：不给后果和办法；续费同步的「一定要关闭」照样提醒
    return closeReminder
      ? { action: '', closeReminder, consequence: '', notes: [] }
      : null;
  }
  const manualCases =
    task.verb === 'renew' &&
    task.stage === 'manual' &&
    !task.channel_unavailable
      ? RENEW_MANUAL_CASES.map((x) => t(x))
      : undefined;
  return { ...base(task), closeReminder, manualCases, notes };
}

/** 关闭对话框里的提示和示例原因：退订、续费同步、开通各不相同 */
export function closeHint(verb: string): { hint: string; placeholder: string } {
  switch (verb) {
    case 'provision': {
      return {
        hint: t(
          '关闭只表示「有人处理过了」，不改任务和实例。原因必填，最多 500 字。',
        ),
        placeholder: t('如：已在上游手工开好，实例已补录'),
      };
    }
    case 'renew': {
      return {
        hint: t(
          '关闭表示已经在上游手工续过了，或者核对过上游到期日已经够了。续费同步在上游手工续费后一定要关闭。原因必填，最多 500 字。',
        ),
        placeholder: t('如：已在上游手工续到 2027-06-30'),
      };
    }
    case 'terminate': {
      return {
        hint: t(
          '关闭表示已经在上游手工删除了机器，会清掉实例的「终止失败」标记。原因必填，最多 500 字。',
        ),
        placeholder: t('如：已在上游手工删除'),
      };
    }
    case 'transfer': {
      return {
        hint: t(
          '关闭表示已经在上游把归属改好了，关闭以后客户才能重新打开上游面板。原因必填，最多 500 字。',
        ),
        placeholder: t('如：已在上游改到新客户名下'),
      };
    }
    default: {
      return {
        hint: t(
          '关闭只表示「有人处理过了」，不改任务和实例。原因必填，最多 500 字。',
        ),
        placeholder: t('如：已在上游手工处理'),
      };
    }
  }
}

/**
 * last_error 里的话不一定是失败原因：排队中、一次都没执行过的是在等（「同一个上游账号正在处理别的开通，稍后自动继续」）；
 * 已取消的是为什么不做了（「由新的改归属任务接着做」）。这两种页面上按普通说明显示、不标红
 */
export const isPlainNote = (task: {
  attempts?: number;
  stage: string;
}): boolean =>
  task.stage === 'cancelled' || (task.stage === 'queued' && !task.attempts);
