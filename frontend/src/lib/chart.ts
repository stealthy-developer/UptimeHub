import type { CheckPoint } from '@/types';

// Helpers for the response time chart, kept free of React so they can be
// tested on their own (see tests/chart.test.mjs).

/** Round axis steps (1, 2 or 5 times a power of ten) from 0 up to at least max. */
export function axisTicks(max: number, count = 4): number[] {
    if (!(max > 0)) return [0, 1];
    const rough = max / count;
    const power = 10 ** Math.floor(Math.log10(rough));
    const step = Math.max(1, ([1, 2, 5, 10].find((m) => m * power >= rough) ?? 10) * power);
    const ticks = [0];
    while (ticks[ticks.length - 1] < max) ticks.push(ticks[ticks.length - 1] + step);
    return ticks;
}

/**
 * Splits points into runs without gaps, so the line breaks where the service
 * wasn't checked or every check failed instead of bridging it.
 */
export function lineSegments(points: CheckPoint[], stepSeconds: number): CheckPoint[][] {
    const segments: CheckPoint[][] = [];
    let previous: number | null = null;
    for (const p of points) {
        const at = new Date(p.start).getTime();
        if (p.avg_ms === null) {
            previous = null;
            continue;
        }
        // Allow one missing step: checks can be rarer than the chart's steps
        if (previous !== null && at - previous <= stepSeconds * 2000) segments[segments.length - 1].push(p);
        else segments.push([p]);
        previous = at;
    }
    return segments;
}

// sparkline draws one value for each step as the path of an SVG that is width by
// height. Steps without a value leave a gap, and one alone is a dot.
export function sparkline(values: (number | null)[], width: number, height: number): string {
    const top = Math.max(...values.map((v) => v ?? 0), 1);
    const x = (i: number) => +((i * width) / Math.max(values.length - 1, 1)).toFixed(1);
    const y = (v: number) => +(height - (v / top) * height).toFixed(1);
    return values.map((v, i) => {
        if (v === null) return '';
        if (i > 0 && values[i - 1] !== null) return `L${x(i)} ${y(v)}`;
        return `M${x(i)} ${y(v)}${values[i + 1] == null ? 'h0' : ''}`;
    }).join('');
}

export function formatMs(ms: number): string {
    return ms >= 1000 ? `${(ms / 1000).toFixed(ms >= 10000 ? 0 : 1)} s` : `${Math.round(ms)} ms`;
}
