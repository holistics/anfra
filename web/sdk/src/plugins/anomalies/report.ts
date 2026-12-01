/**
 * What a check reports, from what detection found in each measure (./detect.ts): to the app, the
 * summary `query.anomalies` answers; to the chart, its annotations; to the panel, each measure's
 * findings. Pure.
 */
import type { AnnotationInput, AnomalySummary, UnusualBucket } from '../../common/types';
import { periodTime, shownLower, type Detection } from './detect';
import { statusLabel, unusualDetail, type Findings } from './findings';

/** One measure's detection, as the summary reads it: its column, what was found, and its values in the chart's rows. */
export interface MeasureDetection {
  measure: string;
  detection: Detection;
  values: ReadonlyMap<string, string>;
}

/**
 * What the app's controls show, over every measure checked: the count's words and the unusual
 * buckets. A bucket unusual in several measures counts once in the words, and is listed for each.
 */
export function summaryOf (checked: readonly MeasureDetection[]): AnomalySummary {
  const unusual = checked.flatMap(({ measure, detection, values }) => detection.unusual.map((bucket): UnusualBucket => ({
    measure,
    at: bucket.at,
    value: values.get(bucket.at) ?? String(bucket.actual),
    direction: bucket.direction,
    swings: Math.abs(bucket.z),
    rebound: !!bucket.rebound,
  })));
  // Earliest first; within a bucket, in the measures' order (the sort is stable).
  const time = (at: string) => periodTime(at) ?? 0;
  unusual.sort((a, b) => time(a.at) - time(b.at));
  const grain = checked.find(({ detection }) => detection.grain)?.detection.grain;
  // Nothing judged in any measure: too little history if any measure had too little, else series that never moved.
  const unjudged = checked.length > 0 && checked.every(({ detection }) => detection.unjudged)
    ? (checked.some(({ detection }) => detection.unjudged === 'history') ? 'history' : 'flat')
    : undefined;
  const sum = (kind: 'above' | 'below' | 'rebounds') => checked.reduce((total, { detection }) => total + detection.counts[kind], 0);
  return {
    measures: checked.map(({ measure }) => measure),
    ...(grain ? { grain } : {}),
    label: statusLabel(new Set(unusual.map((bucket) => bucket.at)).size, grain, unjudged),
    ...(unjudged ? { unjudged } : {}),
    unusual,
    counts: { above: sum('above'), below: sum('below'), rebounds: sum('rebounds') },
  };
}

/**
 * The annotations the chart draws for one measure: each unusual bucket marked, and with `band`, the
 * expected range as a band, over the buckets that were judged (not the opening ones, nor one still
 * in progress). On a chart of several measures, `label` names the measure in each mark's detail.
 */
export function annotationsFor (detection: Detection, period: string, measure: string, options: { band: boolean, label?: string }): AnnotationInput[] {
  const text = (value: number) => String(Number(value.toPrecision(12)));
  const annotations: AnnotationInput[] = [];
  const points = options.band
    ? detection.buckets
      .filter((bucket) => bucket.verdict !== 'not-assessed' && bucket.lower !== undefined && bucket.upper !== undefined)
      .map((bucket) => ({
        at: { [period]: bucket.at },
        lower: text(shownLower(bucket.lower!, detection.nonNegative)),
        upper: text(bucket.upper!),
      }))
    : [];
  if (points.length) {
    annotations.push({
      id: `expected:${measure}`, kind: 'series', anchor: { measure, points }, label: 'Expected range', severity: 'info',
    });
  }
  for (const bucket of detection.unusual) {
    annotations.push({
      id: `unusual:${measure}:${bucket.at}`,
      kind: 'mark',
      anchor: { rows: [{ [period]: bucket.at }], measure },
      label: bucket.rebound ? 'Rebound' : 'Unusual',
      detail: options.label ? `${options.label} ${unusualDetail(bucket)}` : unusualDetail(bucket),
      severity: 'critical',
    });
  }
  return annotations;
}

/** What the panel shows of one measure's detection: the series judged, its notes and its unusual buckets. */
export function findingsOf (detection: Detection, measure: { name: string, label: string }): Findings {
  const { buckets } = detection;
  const last = buckets[buckets.length - 1];
  const assessedFrom = buckets.find((bucket) => bucket.verdict !== 'not-assessed');
  const flatValue = detection.unjudged === 'flat' ? buckets.find((bucket) => bucket.actual !== null)?.actual : undefined;
  return {
    measure: measure.name,
    measureLabel: measure.label,
    grain: detection.grain,
    from: buckets[0]?.at ?? '',
    to: last?.at ?? '',
    k: detection.k,
    assessed: detection.counts.assessed,
    notAssessed: buckets.length - detection.counts.assessed,
    ...(buckets[0]?.reason === 'history' && assessedFrom ? { assessedFrom: assessedFrom.at } : {}),
    ...(last?.reason === 'in-progress' ? { inProgress: last.at } : {}),
    nonNegative: detection.nonNegative,
    unusual: detection.unusual,
    missing: detection.gaps.count,
    ...(detection.gaps.first ? { firstMissing: detection.gaps.first } : {}),
    ...(detection.seasonal ? { seasonal: detection.seasonal } : {}),
    ...(detection.widenedBy ? { widenedBy: detection.widenedBy } : {}),
    ...(detection.unjudged ? { unjudged: detection.unjudged } : {}),
    ...(flatValue !== undefined && flatValue !== null ? { flatValue } : {}),
  };
}
