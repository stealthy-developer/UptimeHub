'use client';

import { useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { Trash2, X } from 'lucide-react';
import { apiErrorMessage, changeServices } from '@/lib/api';
import { bulkChange, bulkFields, countText, type BulkField } from '@/lib/bulk';
import { PlaceBoxes } from '@/components/PlaceFields';
import type { Agent } from '@/types';

/** Changes or deletes the picked services at once. */
export default function BulkEdit({ ids, agents, groups, onDone, onClear }: {
    ids: string[]; agents?: Agent[]; groups: string[]; onDone: () => void; onClear: () => void;
}) {
    const [field, setField] = useState<BulkField>('is_public');
    const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null);
    const change = useMutation({
        mutationFn: (data: Record<string, unknown>) => changeServices({ ids, ...data }),
        onSuccess: (res) => {
            setMessage({ ok: true, text: `Changed ${countText(res.data.changed)}.` });
            onDone();
        },
        onError: (err) => setMessage({ ok: false, text: apiErrorMessage(err) }),
    });
    const remove = useMutation({
        mutationFn: () => changeServices({ ids, delete: true }),
        onSuccess: () => {
            onDone();
            onClear();
        },
        onError: (err) => setMessage({ ok: false, text: apiErrorMessage(err) }),
    });

    const handleSubmit = (e: React.FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        const form = new FormData(e.currentTarget);
        const data = bulkChange(field, String(form.get('value') ?? ''), form.getAll('also_from').map(String));
        if (data) change.mutate(data);
        else setMessage({ ok: false, text: 'Enter a value first.' });
    };

    const { label, min, max } = bulkFields.find((f) => f.field === field)!;
    const busy = change.isPending || remove.isPending;
    return (
        <section aria-label="Change several services" className="glass-card p-4 space-y-3">
            <div className="flex flex-wrap items-center gap-3">
                <p className="text-sm font-medium text-white">{countText(ids.length)} picked</p>
                <button type="button" onClick={onClear} className="text-sm text-slate-400 hover:text-white inline-flex items-center gap-1"><X className="w-4 h-4" /> Clear</button>
                <button
                    type="button"
                    disabled={busy}
                    onClick={() => { if (confirm(`Delete ${countText(ids.length)}? Their history goes with them.`)) remove.mutate(); }}
                    className="ml-auto text-sm text-red-400 hover:text-red-300 inline-flex items-center gap-1.5"
                >
                    <Trash2 className="w-4 h-4" /> Delete them
                </button>
            </div>
            <form onSubmit={handleSubmit} className="flex flex-wrap items-center gap-3">
                <select aria-label="What to change" className="input-field appearance-none !w-auto" value={field} onChange={(e) => { setField(e.target.value as BulkField); setMessage(null); }}>
                    {bulkFields.map((f) => <option key={f.field} value={f.field}>{f.label}</option>)}
                </select>
                {field === 'is_public' ? (
                    <select key={field} name="value" aria-label={label} className="input-field appearance-none !w-auto">
                        <option value="show">Show them</option>
                        <option value="hide">Hide them</option>
                    </select>
                ) : field === 'agent_id' ? (
                    <select key={field} name="value" aria-label={label} className="input-field appearance-none !w-auto max-w-full">
                        {agents?.filter((a) => a.status !== 'inactive').map((a) => <option key={a.id} value={a.id}>{a.built_in ? 'This server (built-in)' : a.name}</option>)}
                    </select>
                ) : field === 'also_from' ? (
                    <PlaceBoxes agents={agents?.filter((a) => a.status !== 'inactive') ?? []} />
                ) : field === 'group_name' ? (
                    <>
                        <input key={field} name="value" aria-label={label} className="input-field !w-56" placeholder="Production" maxLength={255} list="bulk-groups" />
                        <datalist id="bulk-groups">{groups.map((g) => <option key={g} value={g} />)}</datalist>
                    </>
                ) : (
                    <input key={field} name="value" aria-label={label} type="number" min={min} max={max} className="input-field !w-32" required />
                )}
                <button type="submit" className="btn-primary" disabled={busy}>{busy ? 'Saving...' : 'Change them'}</button>
            </form>
            {message && <p role="status" className={`text-sm ${message.ok ? 'text-emerald-400' : 'text-red-400'}`}>{message.text}</p>}
        </section>
    );
}
