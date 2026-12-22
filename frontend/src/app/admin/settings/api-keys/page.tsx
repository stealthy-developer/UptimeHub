'use client';

import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { KeyRound, Plus, Trash2, X } from 'lucide-react';
import CopyField from '@/components/CopyField';
import { apiErrorMessage, createApiKey, deleteApiKey, getApiKeys } from '@/lib/api';
import type { ApiKey } from '@/types';

const day = (iso: string) => new Date(iso).toLocaleDateString(undefined, { dateStyle: 'medium' });

export default function ApiKeysPage() {
    const queryClient = useQueryClient();
    const [showForm, setShowForm] = useState(false);
    const [error, setError] = useState('');
    const [created, setCreated] = useState<ApiKey | null>(null);

    const { data: keys, isLoading } = useQuery<ApiKey[]>({
        queryKey: ['admin-api-keys'],
        queryFn: () => getApiKeys().then((r) => r.data),
    });
    const onError = (err: unknown) => setError(apiErrorMessage(err));
    const done = () => { queryClient.invalidateQueries({ queryKey: ['admin-api-keys'] }); setError(''); };

    const createMutation = useMutation({
        mutationFn: createApiKey,
        onSuccess: (res) => { done(); setShowForm(false); setCreated(res.data); },
        onError,
    });
    const deleteMutation = useMutation({ mutationFn: deleteApiKey, onSuccess: done, onError });

    const handleCreate = (e: React.FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        createMutation.mutate({ name: f.get('name'), role: f.get('role'), expires_in_days: Number(f.get('expires_in_days')) });
    };

    return (
        <div className="space-y-6 animate-fade-in">
            <div className="flex flex-wrap items-center justify-between gap-4">
                <div>
                    <h1 className="text-2xl font-bold text-white flex items-center gap-3">
                        <KeyRound className="w-7 h-7 text-brand-400" />
                        API keys
                    </h1>
                    <p className="text-slate-400 mt-1">Let scripts and pipelines use UptimeHub without a password.</p>
                </div>
                <button onClick={() => { setShowForm(!showForm); setCreated(null); }} className="btn-primary flex items-center gap-2">
                    <Plus className="w-4 h-4" />
                    New key
                </button>
            </div>

            {error && <div className="bg-red-500/10 border border-red-500/30 text-red-400 text-sm rounded-xl px-4 py-3">{error}</div>}

            {created?.token && (
                <div className="glass-card p-6 border-emerald-500/30 space-y-4">
                    <div className="flex items-start justify-between gap-4">
                        <p className="text-sm text-emerald-400">
                            “{created.name}” is ready. Copy the key now: it is not shown again.
                        </p>
                        <button onClick={() => setCreated(null)} className="text-slate-400 hover:text-white" aria-label="Close">
                            <X className="w-5 h-5" />
                        </button>
                    </div>
                    <CopyField label="Key" value={created.token} />
                    <CopyField label="Example" value={`curl -H "Authorization: Bearer ${created.token}" ${window.location.origin}/api/admin/services`} />
                </div>
            )}

            {showForm && (
                <div className="glass-card p-6 animate-slide-up">
                    <form onSubmit={handleCreate} className="grid grid-cols-1 md:grid-cols-3 gap-4">
                        <label className="block text-sm font-medium text-slate-300">
                            What is it for?
                            <input name="name" className="input-field mt-1" placeholder="Deploy pipeline" maxLength={100} required />
                        </label>
                        <label className="block text-sm font-medium text-slate-300">
                            It may
                            <select name="role" className="input-field appearance-none mt-1" defaultValue="viewer">
                                <option value="viewer">Only read</option>
                                <option value="admin">Read and change</option>
                            </select>
                        </label>
                        <label className="block text-sm font-medium text-slate-300">
                            It works for
                            <select name="expires_in_days" className="input-field appearance-none mt-1" defaultValue="90">
                                <option value="30">30 days</option>
                                <option value="90">90 days</option>
                                <option value="365">1 year</option>
                                <option value="0">As long as it exists</option>
                            </select>
                        </label>
                        <p className="md:col-span-3 text-xs text-slate-400">
                            A key never does more than you may do yourself, and stops working when your account is deleted. It can’t manage users, passwords or keys.
                        </p>
                        <div className="md:col-span-3">
                            <button type="submit" className="btn-primary" disabled={createMutation.isPending}>
                                {createMutation.isPending ? 'Creating...' : 'Create key'}
                            </button>
                        </div>
                    </form>
                </div>
            )}

            <div className="glass-card divide-y divide-slate-700/30">
                {isLoading && <p className="p-8 text-center text-slate-400">Loading keys...</p>}
                {keys?.length === 0 && <p className="p-8 text-center text-slate-400">There are no API keys yet.</p>}
                {keys?.map((key) => {
                    const expired = !!key.expires_at && new Date(key.expires_at) <= new Date();
                    return (
                        <div key={key.id} className="p-4 sm:px-6 flex items-center justify-between gap-4">
                            <div className="min-w-0">
                                <p className="font-medium text-white break-words">
                                    {key.name}
                                    <span className="text-xs text-slate-400 font-normal ml-2">{key.role === 'admin' ? 'read and change' : 'only read'}</span>
                                </p>
                                <p className="text-xs text-slate-500 mt-1 break-words">
                                    <span className="font-mono">{key.hint}…</span> · made by {key.created_by} ·{' '}
                                    {key.last_used_at ? `last used ${day(key.last_used_at)}` : 'never used'} ·{' '}
                                    <span className={expired ? 'text-red-400' : ''}>
                                        {!key.expires_at ? 'no end date' : `${expired ? 'ended' : 'works until'} ${day(key.expires_at)}`}
                                    </span>
                                </p>
                            </div>
                            <button
                                onClick={() => { if (confirm(`Delete “${key.name}”? What uses it stops working at once.`)) deleteMutation.mutate(key.id); }}
                                className="p-2 shrink-0 text-slate-400 hover:text-red-400 hover:bg-red-500/10 rounded-lg"
                                aria-label={`Delete ${key.name}`}
                            >
                                <Trash2 className="w-4 h-4" />
                            </button>
                        </div>
                    );
                })}
            </div>
        </div>
    );
}
