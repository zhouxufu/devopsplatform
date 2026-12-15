// One tone vocabulary for build, artifact and release records, shared by the
// application list, the detail overview and every record table.
const tones={
 success:'ok',
 blocked:'danger',failed:'danger',rejected:'danger',timed_out:'danger','rollback-failed':'danger',
 running:'info',queued:'info',rolling_back:'info',
 waiting_confirmation:'warn',reviewing:'warn',uncertain:'warn',pending_approval:'warn',waiting_manual:'warn',waiting_next_batch:'warn',waiting_deploy:'warn',needs_review:'warn',
 canceled:'mute',interrupted:'mute','rolled-back':'mute',
}
export function statusTone(status){return tones[status]||'mute'}
