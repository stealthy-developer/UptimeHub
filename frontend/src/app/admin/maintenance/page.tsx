'use client';

import { useState } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { format } from 'date-fns';
import {
    getAdminMaintenance,
    getAdminServices,
    createMaintenance,
    updateMaintenance,
    deleteMaintenance,
    apiErrorMessage,
} from '@/lib/api';
import { useCanChange } from '@/lib/useMe';
import type { MaintenanceWindow, Service } from '@/types';
import { repeatText } from '@/lib/answers';
import { Wrench, Plus, Pencil, Trash2, X } from 'lucide-react';

// toLocalInput formats an ISO time for a datetime-local input (local time).
function toLocalInput(iso?: string): string {
    if (!iso) return '';
    const d = new Date(iso);
    const pad = (n: number) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function windowState(w: MaintenanceWindow, now: number): 'active' | 'upcoming' | 'past' {
    const start = new Date(w.scheduled_start).getTime();
    const end = new Date(w.scheduled_end).getTime();
    if (now >= end) return 'past';
    if (now >= start) return 'active';
    return 'upcoming';
}

const stateStyles = {
    active: 'bg-amber-500/15 text-amber-400 border-amber-500/30',
    upcoming: 'bg-brand-500/15 text-brand-400 border-brand-500/30',
    past: 'bg-slate-700/40 text-slate-400 border-slate-600/40',
};

export default function MaintenancePage() {
    const queryClient = useQueryClient();
    const canChange = useCanChange();
    const [editing, setEditing] = useState<MaintenanceWindow | null>(null);
    const [showForm, setShowForm] = useState(false);
    const [selected, setSelected] = useState<string[]>([]);
    const [error, setError] = useState('');

    const { data: windows, isLoading } = useQuery<MaintenanceWindow[]>({
        queryKey: ['admin-maintenance'],
        queryFn: () => getAdminMaintenance().then((r) => r.data),
    });
    const { data: services } = useQuery<Service[]>({
        queryKey: ['admin-services'],
        queryFn: () => getAdminServices().then((r) => r.data),
    });

    const done = () => {
        queryClient.invalidateQueries({ queryKey: ['admin-maintenance'] });
        setShowForm(false);
        setEditing(null);
        setError('');
    };
    const onError = (err: unknown) => setError(apiErrorMessage(err));

    const saveMutation = useMutation({
        mutationFn: ({ id, data }: { id?: string; data: Record<string, unknown> }) =>
            id ? updateMaintenance(id, data) : createMaintenance(data),
        onSuccess: done,
        onError,
    });
    const deleteMutation = useMutation({
        mutationFn: (id: string) => deleteMaintenance(id),
        onSuccess: done,
        onError,
    });

    const openForm = (w: MaintenanceWindow | null) => {
        setEditing(w);
        setSelected(w?.service_ids ?? []);
        setShowForm(true);
        setError('');
    };

    const handleSubmit = (e: React.FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        const start = new Date(String(f.get('scheduled_start')));
        const end = new Date(String(f.get('scheduled_end')));
        if (!(end > start)) {
            setError('The end must be after the start.');
            return;
        }
        saveMutation.mutate({
            id: editing?.id,
            data: {
                title: f.get('title'),
                description: f.get('description'),
                service_ids: selected,
                scheduled_start: start.toISOString(),
                scheduled_end: end.toISOString(),
                repeats: f.get('repeats'),
                // By the clock of whoever set it up, also after a change by somebody elsewhere
                time_zone: editing?.time_zone || Intl.DateTimeFormat().resolvedOptions().timeZone,
            },
        });
    };

    const toggle = (id: string) =>
        setSelected((cur) => (cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]));

    const serviceName = (id: string) => services?.find((s) => s.id === id)?.name ?? 'Deleted service';
    const now = Date.now();

    return (
        <div className="space-y-6 animate-fade-in">
            <div className="flex flex-wrap items-center justify-between gap-4">
                <div>
                    <h1 className="text-2xl font-bold text-white flex items-center gap-3">
                        <Wrench className="w-7 h-7 text-brand-400" />
                        Maintenance
                    </h1>
                    <p className="text-slate-400 mt-1">
                        During a window, outages of its services open no incident, send no alert and don’t count as downtime.
                    </p>
                </div>
                {canChange && (
                    <button onClick={() => openForm(null)} className="btn-primary flex items-center gap-2">
                        <Plus className="w-4 h-4" />
                        Schedule
                    </button>
                )}
            </div>

            {error && (
                <div className="bg-red-500/10 border border-red-500/30 text-red-400 text-sm rounded-xl px-4 py-3">{error}</div>
            )}

            {showForm && (
                <div className="glass-card p-6 animate-slide-up">
                    <div className="flex items-center justify-between mb-4">
                        <h3 className="text-lg font-semibold text-white">{editing ? 'Edit maintenance' : 'New maintenance'}</h3>
                        <button onClick={() => { setShowForm(false); setEditing(null); }} className="text-slate-400 hover:text-white" aria-label="Close">
                            <X className="w-5 h-5" />
                        </button>
                    </div>
                    <form key={editing?.id ?? 'new'} onSubmit={handleSubmit} className="grid grid-cols-1 md:grid-cols-2 gap-4">
                        <div className="md:col-span-2">
                            <label htmlFor="field-title" className="block text-sm font-medium text-slate-300 mb-1">Title</label>
                            <input id="field-title" name="title" className="input-field" defaultValue={editing?.title} placeholder="Database upgrade" required />
                        </div>
                        <div className="md:col-span-2">
                            <label htmlFor="field-description" className="block text-sm font-medium text-slate-300 mb-1">Description (shown on the status page)</label>
                            <textarea id="field-description" name="description" className="input-field" rows={2} defaultValue={editing?.description} />
                        </div>
                        <div>
                            <label htmlFor="field-scheduled-start" className="block text-sm font-medium text-slate-300 mb-1">Starts</label>
                            <input id="field-scheduled-start" name="scheduled_start" type="datetime-local" className="input-field" defaultValue={toLocalInput(editing?.scheduled_start)} required />
                        </div>
                        <div>
                            <label htmlFor="field-scheduled-end" className="block text-sm font-medium text-slate-300 mb-1">Ends</label>
                            <input id="field-scheduled-end" name="scheduled_end" type="datetime-local" className="input-field" defaultValue={toLocalInput(editing?.scheduled_end)} required />
                        </div>
                        <div className="md:col-span-2">
                            <label htmlFor="field-repeats" className="block text-sm font-medium text-slate-300 mb-1">Repeats</label>
                            <select id="field-repeats" name="repeats" className="input-field appearance-none" defaultValue={editing?.repeats ?? ''}>
                                <option value="">Never</option>
                                <option value="daily">Every day</option>
                                <option value="weekly">Every week</option>
                                <option value="monthly">Every month</option>
                            </select>
                            <p className="text-xs text-slate-400 mt-1">For backups and updates that run by themselves. Visitors see a daily one only while it runs, others a day before.</p>
                        </div>
                        <div className="md:col-span-2">
                            <p className="block text-sm font-medium text-slate-300 mb-1">Services</p>
                            <p className="text-xs text-slate-500 mb-2">Leave all unticked to cover every service.</p>
                            <div className="grid grid-cols-1 md:grid-cols-2 gap-2 max-h-56 overflow-y-auto">
                                {services?.map((svc) => (
                                    <label key={svc.id} className="flex items-center gap-2 text-sm text-slate-300">
                                        <input
                                            type="checkbox"
                                            checked={selected.includes(svc.id)}
                                            onChange={() => toggle(svc.id)}
                                            className="w-4 h-4 rounded border-slate-600 text-brand-500 focus:ring-brand-500"
                                        />
                                        {svc.name}
                                    </label>
                                ))}
                            </div>
                        </div>
                        <div className="md:col-span-2">
                            <button type="submit" className="btn-primary" disabled={saveMutation.isPending}>
                                {saveMutation.isPending ? 'Saving...' : editing ? 'Save changes' : 'Schedule maintenance'}
                            </button>
                        </div>
                    </form>
                </div>
            )}

            <div className="glass-card overflow-hidden">
                {isLoading ? (
                    <div className="p-8 text-center text-slate-400">Loading maintenance...</div>
                ) : windows && windows.length > 0 ? (
                    <div className="divide-y divide-slate-700/30">
                        {windows.map((w) => {
                            const state = windowState(w, now);
                            return (
                                <div key={w.id} className="p-5 flex items-start justify-between gap-4 hover:bg-slate-800/30 transition-colors">
                                    <div>
                                        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                                            <span className="font-medium text-white">{w.title}</span>
                                            <span className={`text-xs px-2 py-0.5 rounded-full border ${stateStyles[state]}`}>{state}</span>
                                        </div>
                                        <p className="text-sm text-slate-400 mt-1">
                                            {format(new Date(w.scheduled_start), 'MMM d, yyyy HH:mm')} to {format(new Date(w.scheduled_end), 'MMM d, yyyy HH:mm')}
                                            {w.repeats && `, ${repeatText(w.repeats)}`}
                                        </p>
                                        <p className="text-xs text-slate-500 mt-1">
                                            {w.service_ids && w.service_ids.length > 0
                                                ? w.service_ids.map(serviceName).join(', ')
                                                : 'All services'}
                                        </p>
                                    </div>
                                    {canChange && <div className="flex items-center gap-1 shrink-0">
                                        <button
                                            onClick={() => openForm(w)}
                                            className="p-2 text-slate-400 hover:text-white hover:bg-slate-700/50 rounded-lg transition-colors"
                                            title="Edit"
                                        >
                                            <Pencil className="w-4 h-4" />
                                        </button>
                                        <button
                                            onClick={() => { if (confirm(`Delete "${w.title}"?`)) deleteMutation.mutate(w.id); }}
                                            className="p-2 text-slate-400 hover:text-red-400 hover:bg-red-500/10 rounded-lg transition-colors"
                                            title="Delete"
                                        >
                                            <Trash2 className="w-4 h-4" />
                                        </button>
                                    </div>}
                                </div>
                            );
                        })}
                    </div>
                ) : (
                    <div className="p-8 text-center text-slate-400">No maintenance scheduled.</div>
                )}
            </div>
        </div>
    );
}
