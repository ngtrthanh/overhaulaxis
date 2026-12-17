/* Pure presentation helpers. No network, device writes, or authentication. */
export function telemetry(sample, now = Date.now(), staleAfterMs = 5000) {
  if (!sample || sample.value == null || !Number.isFinite(sample.value) || !Number.isFinite(sample.timestamp) || !Number.isFinite(now) || !Number.isFinite(staleAfterMs) || staleAfterMs <= 0 || sample.timestamp > now) return {state:'unknown', value:null, ageMs:null};
  const ageMs = now - sample.timestamp;
  if (ageMs >= staleAfterMs) return {state:'stale',value:null,ageMs};
  return {state:'normal',value:sample.value,ageMs};
}
export function formatValue(value, locale='vi-VN', digits=2){return Number.isFinite(value)?new Intl.NumberFormat(locale,{minimumFractionDigits:digits,maximumFractionDigits:digits}).format(value):'—';}
export function actionView({allowed=false,available=false,connected=false,reason=''}={}){return {disabled:!(allowed&&available&&connected),reason:!allowed?'Not authorized':!connected?'Disconnected':!available?(reason||'Unavailable'):''};}
