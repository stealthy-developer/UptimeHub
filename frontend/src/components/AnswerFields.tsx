'use client';

import { useState } from 'react';
import { Plus, X } from 'lucide-react';
import type { Agent, Service } from '@/types';
import { isOlder } from '@/lib/session';

let lastRow = 0;
const newRow = (name = '') => ({ id: ++lastRow, name });

/** The part of the service form about what an answer must look like. */
export default function AnswerFields({ service, type, agents }: { service: Service | null; type: 'http' | 'tcp' | 'ping'; agents?: Agent[] }) {
    const web = type === 'http';
    const stored = service?.header_names ?? [];
    const [rows, setRows] = useState(() => stored.map(newRow));
    const inUse = Boolean(service && (service.expect_text || service.status_codes || service.slow_ms || stored.length));
    const old = agents?.filter((a) => !a.built_in && isOlder(a.metadata?.version, '0.10.0')) ?? [];

    return (
        <details className="md:col-span-2 rounded-xl border border-slate-700 px-4 py-3" open={inUse}>
            <summary className="cursor-pointer text-sm font-medium text-slate-300">
                {web ? 'What a good answer looks like' : 'Response time'}
            </summary>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4 mt-4">
                {web && <>
                    <div className="md:col-span-2">
                        <label htmlFor="field-expect-text" className="block text-sm font-medium text-slate-300 mb-1">Text on the page</label>
                        <input id="field-expect-text" name="expect_text" className="input-field" maxLength={500} placeholder="Add to basket" defaultValue={service?.type === 'dns' ? '' : service?.expect_text} />
                        <p className="text-xs text-slate-400 mt-1">Down when the page answers but doesn’t have this text, such as an error or parking page. Capitals count.</p>
                    </div>
                    <div>
                        <label htmlFor="field-status-codes" className="block text-sm font-medium text-slate-300 mb-1">Accepted status codes</label>
                        <input id="field-status-codes" name="status_codes" className="input-field" placeholder="200-399" defaultValue={service?.status_codes} />
                        <p className="text-xs text-slate-400 mt-1">Such as 200-299, 401</p>
                    </div>
                </>}
                <div>
                    <label htmlFor="field-slow-ms" className="block text-sm font-medium text-slate-300 mb-1">Slow from (ms)</label>
                    <input id="field-slow-ms" name="slow_ms" type="number" min={0} max={299999} className="input-field" placeholder="Never" defaultValue={service?.slow_ms || ''} />
                    <p className="text-xs text-slate-400 mt-1">You get a warning after 5 slow minutes. It doesn’t count as downtime.</p>
                </div>
                {web && (
                    <div className="md:col-span-2">
                        <p className="text-sm font-medium text-slate-300 mb-1">Headers to send</p>
                        <div className="space-y-2">
                            {rows.map((row) => (
                                <div key={row.id} className="flex gap-2">
                                    <input name="header_name" aria-label="Header name" className="input-field" placeholder="Authorization" defaultValue={row.name} />
                                    <input
                                        name="header_value"
                                        aria-label="Header value"
                                        className="input-field"
                                        autoComplete="off"
                                        placeholder={row.name ? 'Stored. Leave empty to keep it' : 'Bearer ...'}
                                    />
                                    <button type="button" onClick={() => setRows(rows.filter((r) => r.id !== row.id))} className="p-2 text-slate-400 hover:text-red-400" aria-label="Remove this header">
                                        <X className="w-4 h-4" />
                                    </button>
                                </div>
                            ))}
                        </div>
                        <button type="button" onClick={() => setRows([...rows, newRow()])} className="text-sm text-brand-400 hover:text-brand-300 inline-flex items-center gap-1.5 mt-2">
                            <Plus className="w-4 h-4" /> Add a header
                        </button>
                    </div>
                )}
                {web && old.length > 0 && (
                    <p className="md:col-span-2 text-xs text-amber-400">
                        Agents before 0.10 don’t look at the text, status codes and headers. Upgrade {old.map((a) => a.name).join(', ')} first.
                    </p>
                )}
            </div>
        </details>
    );
}
