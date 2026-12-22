'use client';

import { useEffect, useRef, useState } from 'react';
import type { CheckPoint } from '@/types';
import { axisTicks, formatMs, lineSegments } from '@/lib/chart';

const HEIGHT = 250;
const LEFT = 56;
const RIGHT = 12;
const TOP = 12;
const PLOT_BOTTOM = 200; // the failed checks sit in a row of their own below
const FAIL_TOP = 208;
const FAIL_HEIGHT = 10;

interface Props {
    points: CheckPoint[];
    hours: number;
    stepSeconds: number;
}

/** Average response time as a line, with failed checks marked underneath. */
export default function ResponseTimeChart({ points, hours, stepSeconds }: Props) {
    const svg = useRef<SVGSVGElement>(null);
    const [active, setActive] = useState<number | null>(null);

    // Draw at the size on screen, so text stays readable on phones and
    // doesn't grow on wide windows
    const [width, setWidth] = useState(900);
    useEffect(() => {
        const el = svg.current;
        if (!el) return;
        const observer = new ResizeObserver(([entry]) => setWidth(Math.max(280, Math.round(entry.contentRect.width))));
        observer.observe(el);
        return () => observer.disconnect();
    }, []);

    // End at the newest point's step, so the chart doesn't move on every render
    const newest = points.length ? new Date(points[points.length - 1].start).getTime() : 0;
    const end = newest + stepSeconds * 1000;
    // The oldest step may begin a little before the range
    const start = Math.min(end - hours * 3600_000, points.length ? new Date(points[0].start).getTime() : end);

    const ticks = axisTicks(Math.max(0, ...points.map((p) => p.avg_ms ?? 0)));
    const top = ticks[ticks.length - 1];
    const x = (t: number) => LEFT + ((t - start) / (end - start)) * (width - LEFT - RIGHT);
    const y = (ms: number) => PLOT_BOTTOM - (ms / top) * (PLOT_BOTTOM - TOP);
    const at = (p: CheckPoint) => x(new Date(p.start).getTime() + stepSeconds * 500);
    const stepWidth = Math.max(3, x(start + stepSeconds * 1000) - LEFT - 2);

    const timeLabel = (t: number, withDate = hours > 24) =>
        new Date(t).toLocaleString(undefined, withDate
            ? { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }
            : { hour: '2-digit', minute: '2-digit' });
    const dayLabel = (t: number) => new Date(t).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
    const tickCount = width < 520 ? 2 : 4;
    const timeTicks = Array.from({ length: tickCount + 1 }, (_, i) => start + ((end - start) * i) / tickCount);

    const pick = (clientX: number) => {
        const box = svg.current?.getBoundingClientRect();
        if (!box || !points.length) return;
        const px = ((clientX - box.left) / box.width) * width;
        let best = 0;
        points.forEach((p, i) => {
            if (Math.abs(at(p) - px) < Math.abs(at(points[best]) - px)) best = i;
        });
        setActive(best);
    };

    const onKeyDown = (e: React.KeyboardEvent) => {
        if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
        e.preventDefault();
        const from = active ?? (e.key === 'ArrowLeft' ? points.length : -1);
        setActive(Math.min(points.length - 1, Math.max(0, from + (e.key === 'ArrowLeft' ? -1 : 1))));
    };

    const failures = points.reduce((n, p) => n + p.failures, 0);
    const checks = points.reduce((n, p) => n + p.checks, 0);
    const current = active === null ? null : points[active];
    const currentLeft = current ? (at(current) / width) * 100 : 0;

    return (
        <div>
            <div className="flex flex-wrap gap-x-5 gap-y-1 text-xs text-slate-400 mb-2">
                <span className="flex items-center gap-2">
                    <span className="w-4 h-0.5 rounded bg-brand-400" aria-hidden /> Average response time
                </span>
                <span className="flex items-center gap-2">
                    <span className="w-2 h-2.5 rounded-sm bg-red-500" aria-hidden /> Failed checks ({failures} of {checks})
                </span>
            </div>
            <div className="relative">
                <svg
                    ref={svg}
                    viewBox={`0 0 ${width} ${HEIGHT}`}
                    height={HEIGHT}
                    className="block w-full outline-none focus-visible:ring-1 focus-visible:ring-brand-500 rounded-lg"
                    role="img"
                    aria-label={`Response time over the last ${hours} hours. ${failures} of ${checks} checks failed. The table below has every value.`}
                    tabIndex={0}
                    onPointerMove={(e) => pick(e.clientX)}
                    onPointerDown={(e) => pick(e.clientX)}
                    onPointerLeave={() => setActive(null)}
                    onBlur={() => setActive(null)}
                    onKeyDown={onKeyDown}
                >
                    {ticks.map((t) => (
                        <g key={t}>
                            <line x1={LEFT} x2={width - RIGHT} y1={y(t)} y2={y(t)} className="stroke-slate-700/60" strokeWidth={1} />
                            <text x={LEFT - 8} y={y(t) + 4} textAnchor="end" className="fill-slate-400 text-[12px]">{formatMs(t)}</text>
                        </g>
                    ))}
                    {timeTicks.map((t, i) => (
                        <text
                            key={t}
                            x={x(t)}
                            y={HEIGHT - 14}
                            textAnchor={i === 0 ? 'start' : i === timeTicks.length - 1 ? 'end' : 'middle'}
                            className="fill-slate-400 text-[12px]"
                        >
                            {hours > 24 ? dayLabel(t) : timeLabel(t)}
                        </text>
                    ))}

                    {lineSegments(points, stepSeconds).map((segment) => segment.length === 1 ? (
                        <circle key={segment[0].start} cx={at(segment[0])} cy={y(segment[0].avg_ms ?? 0)} r={2.5} className="fill-brand-400" />
                    ) : (
                        <polyline
                            key={segment[0].start}
                            points={segment.map((p) => `${at(p)},${y(p.avg_ms ?? 0)}`).join(' ')}
                            className="stroke-brand-400"
                            fill="none"
                            strokeWidth={2}
                            strokeLinejoin="round"
                            strokeLinecap="round"
                        />
                    ))}
                    {points.filter((p) => p.failures > 0).map((p) => (
                        <rect key={p.start} x={at(p) - stepWidth / 2} y={FAIL_TOP} width={stepWidth} height={FAIL_HEIGHT} rx={2} className="fill-red-500" />
                    ))}

                    {current && (
                        <g>
                            <line x1={at(current)} x2={at(current)} y1={TOP} y2={FAIL_TOP + FAIL_HEIGHT} className="stroke-slate-400" strokeWidth={1} />
                            {current.avg_ms !== null && (
                                <circle cx={at(current)} cy={y(current.avg_ms)} r={5} className="fill-brand-400 stroke-slate-900" strokeWidth={2} />
                            )}
                        </g>
                    )}
                </svg>
                {current && (
                    <div
                        className="absolute top-2 pointer-events-none bg-slate-900 border border-slate-700 rounded-lg px-3 py-2 text-xs text-slate-300 whitespace-nowrap shadow-xl"
                        style={currentLeft > 55 ? { right: `${100 - currentLeft + 1.5}%` } : { left: `${currentLeft + 1.5}%` }}
                    >
                        <p className="text-slate-400">{timeLabel(new Date(current.start).getTime())}</p>
                        <p className="text-white font-semibold">
                            {current.avg_ms === null ? 'No answer' : `${formatMs(current.avg_ms)} on average`}
                        </p>
                        {current.max_ms !== null && <p>Slowest {formatMs(current.max_ms)}</p>}
                        <p>{current.failures > 0 ? `${current.failures} of ${current.checks} checks failed` : `${current.checks} checks passed`}</p>
                    </div>
                )}
            </div>

            <details className="mt-2 text-sm">
                <summary className="cursor-pointer text-slate-400 hover:text-white w-fit">Show as a table</summary>
                <div className="mt-2 max-h-72 overflow-auto rounded-lg border border-slate-700/50">
                    <table className="w-full text-left text-xs">
                        <thead className="sticky top-0 bg-slate-900 text-slate-400">
                            <tr>
                                <th className="py-2 px-3 font-medium">From</th>
                                <th className="py-2 px-3 font-medium">Average</th>
                                <th className="py-2 px-3 font-medium">Slowest</th>
                                <th className="py-2 px-3 font-medium">Checks</th>
                                <th className="py-2 px-3 font-medium">Failed</th>
                            </tr>
                        </thead>
                        <tbody className="divide-y divide-slate-700/30 text-slate-300">
                            {[...points].reverse().map((p) => (
                                <tr key={p.start}>
                                    <td className="py-1.5 px-3 whitespace-nowrap">{timeLabel(new Date(p.start).getTime(), true)}</td>
                                    <td className="py-1.5 px-3">{p.avg_ms === null ? 'No answer' : formatMs(p.avg_ms)}</td>
                                    <td className="py-1.5 px-3">{p.max_ms === null ? 'No answer' : formatMs(p.max_ms)}</td>
                                    <td className="py-1.5 px-3">{p.checks}</td>
                                    <td className="py-1.5 px-3">{p.failures}</td>
                                </tr>
                            ))}
                        </tbody>
                    </table>
                </div>
            </details>
        </div>
    );
}
