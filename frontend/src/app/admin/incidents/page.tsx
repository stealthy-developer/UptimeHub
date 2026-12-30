'use client';

import { useInfiniteQuery, useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { getAdminIncidents, getAdminServices, createIncident, updateIncident, deleteIncident, apiErrorMessage, INCIDENTS_SHOWN } from '@/lib/api';
import { byOutage, changeBefore } from '@/lib/outages';
import TakeIncident from '@/components/TakeIncident';
import { useCanChange } from '@/lib/useMe';
import type { Incident, Service } from '@/types';
import { useState } from 'react';
import Link from 'next/link';
import { AlertTriangle, Pencil, Plus, Trash2, X } from 'lucide-react';

export default function IncidentsPage() {
    const queryClient = useQueryClient();
    const canChange = useCanChange();
    const [showForm, setShowForm] = useState(false);
    const [editing, setEditing] = useState<Incident | null>(null);
    const [updatingId, setUpdatingId] = useState<string | null>(null);
    const [updateStatus, setUpdateStatus] = useState('');
    const [updateMessage, setUpdateMessage] = useState('');
    const [error, setError] = useState('');

    const { data, isLoading, error: loadError, hasNextPage, fetchNextPage, isFetchingNextPage } = useInfiniteQuery({
        queryKey: ['admin-incidents', 'pages'],
        queryFn: ({ pageParam }) => getAdminIncidents(pageParam).then((r) => r.data as Incident[]),
        initialPageParam: undefined as string | undefined,
        // Open incidents from long ago come after the newest ones
        getNextPageParam: (last) => (last.length >= INCIDENTS_SHOWN ? last[INCIDENTS_SHOWN - 1].created_at : undefined),
    });
    // An open one from long ago is in two parts
    const incidents = data && [...new Map(data.pages.flat().map((i) => [i.id, i])).values()];

    const { data: services } = useQuery<Service[]>({
        queryKey: ['admin-services'],
        queryFn: () => getAdminServices().then((r) => r.data),
    });

    const closeForm = () => { setShowForm(false); setEditing(null); };
    const closeUpdate = () => { setUpdatingId(null); setUpdateStatus(''); setUpdateMessage(''); };
    const onSuccess = () => {
        queryClient.invalidateQueries({ queryKey: ['admin-incidents'] });
        closeForm();
        closeUpdate();
        setError('');
    };
    const onError = (err: unknown) => setError(apiErrorMessage(err));

    const createMutation = useMutation({ mutationFn: createIncident, onSuccess, onError });
    const updateMutation = useMutation({
        mutationFn: ({ id, data }: { id: string; data: Record<string, unknown> }) => updateIncident(id, data),
        onSuccess,
        onError,
    });
    const deleteMutation = useMutation({ mutationFn: deleteIncident, onSuccess, onError });
    const saving = createMutation.isPending || updateMutation.isPending;

    const handleSubmit = (e: React.FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        const text = { title: f.get('title'), description: f.get('description'), severity: f.get('severity') };
        if (editing) {
            updateMutation.mutate({ id: editing.id, data: text });
        } else {
            createMutation.mutate({ ...text, status: f.get('status'), service_id: f.get('service_id') || null });
        }
    };

    const openEdit = (incident: Incident) => {
        setEditing(incident);
        setShowForm(true);
        setError('');
        window.scrollTo({ top: 0, behavior: 'smooth' });
    };

    const statusColors: Record<string, string> = {
        investigating: 'status-down',
        identified: 'status-degraded',
        monitoring: 'status-partial',
        resolved: 'status-up',
    };

    const card = (incident: Incident, together = false) => (
        <div key={incident.id} className="glass-card p-4 sm:p-6">
            <div className="flex flex-col-reverse sm:flex-row items-start justify-between gap-3 mb-3">
                <div>
                    <h3 className="text-lg font-semibold text-white">{incident.title}</h3>
                    <p className="text-sm text-slate-400 mt-1">{incident.description}</p>
                    {incident.cause && (
                        <p className="text-sm text-slate-300 mt-1">Reason: {incident.cause}</p>
                    )}
                    {incident.changes?.map((change) => (
                        <p key={change.id} className="text-sm text-amber-300 mt-1 break-words">{changeBefore(change, incident.started_at)}</p>
                    ))}
                    {incident.service_id && incident.service && (
                        <Link
                            href={`/admin/services/detail?id=${incident.service_id}`}
                            className="inline-block text-sm text-brand-400 hover:text-brand-300 hover:underline underline-offset-4 mt-1"
                        >
                            Checks and response times
                        </Link>
                    )}
                </div>
                <div className="flex items-center gap-2">
                    <span className={`status-badge ${statusColors[incident.status] || 'status-unknown'}`}>
                        {incident.status}
                    </span>
                    <span className={`status-badge ${incident.severity === 'critical' ? 'status-down' : incident.severity === 'major' ? 'status-degraded' : 'status-partial'}`}>
                        {incident.severity}
                    </span>
                </div>
            </div>

            <div className="text-xs text-slate-500 font-mono mb-3">
                Started: {new Date(incident.failing_since ?? incident.started_at).toLocaleString()}
                {incident.resolved_at && ` — Resolved: ${new Date(incident.resolved_at).toLocaleString()}`}
            </div>

            {/* For services that failed together, this is above all of them */}
            {!together && incident.status !== 'resolved' && <div className="mb-3"><TakeIncident incident={incident} /></div>}

            {/* Timeline */}
            {incident.updates && incident.updates.length > 0 && (
                <div className="border-t border-slate-700/50 pt-3 mt-3 space-y-2">
                    {incident.updates.map((update) => (
                        <div key={update.id} className="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-sm">
                            <span className={`status-badge text-xs ${statusColors[update.status] || 'status-unknown'}`}>
                                {update.status}
                            </span>
                            <span className="text-slate-300 basis-full order-last sm:order-none sm:basis-0 sm:flex-1">{update.message}</span>
                            <span className="text-slate-500 text-xs font-mono whitespace-nowrap">
                                {new Date(update.created_at).toLocaleTimeString()}
                            </span>
                        </div>
                    ))}
                </div>
            )}

            {/* Update form */}
            {canChange && (
                <div className="border-t border-slate-700/50 pt-3 mt-3">
                    {updatingId === incident.id ? (
                        <form
                            onSubmit={(e) => { e.preventDefault(); updateMutation.mutate({ id: incident.id, data: { status: updateStatus, message: updateMessage } }); }}
                            className="space-y-3"
                        >
                            <select
                                value={updateStatus}
                                onChange={(e) => setUpdateStatus(e.target.value)}
                                className="input-field"
                                aria-label="Status"
                                required
                            >
                                <option value="">Select status...</option>
                                <option value="investigating">Investigating</option>
                                <option value="identified">Identified</option>
                                <option value="monitoring">Monitoring</option>
                                <option value="resolved">Resolved</option>
                            </select>
                            <textarea
                                value={updateMessage}
                                onChange={(e) => setUpdateMessage(e.target.value)}
                                className="input-field min-h-[60px]"
                                placeholder="Update message..."
                                aria-label="Message"
                                required
                            />
                            {incident.status === 'resolved' && updateStatus && updateStatus !== 'resolved' && (
                                <p className="text-xs text-amber-400">This opens the incident again.</p>
                            )}
                            <div className="flex gap-2">
                                <button type="submit" className="btn-primary text-sm" disabled={saving}>
                                    Post Update
                                </button>
                                <button type="button" onClick={closeUpdate} className="btn-secondary text-sm">
                                    Cancel
                                </button>
                            </div>
                        </form>
                    ) : (
                        <div className="flex items-center gap-1">
                            <button onClick={() => { closeUpdate(); setUpdatingId(incident.id); }} className="btn-secondary text-sm mr-auto">
                                Post Update
                            </button>
                            <button onClick={() => openEdit(incident)} className="p-2 text-slate-400 hover:text-white hover:bg-slate-700/50 rounded-lg" title="Edit" aria-label={`Edit ${incident.title}`}>
                                <Pencil className="w-4 h-4" />
                            </button>
                            {/* One that UptimeHub opened has to be over first */}
                            {(incident.is_manual || incident.status === 'resolved') && (
                                <button
                                    onClick={() => { if (confirm(`Delete “${incident.title}” and its updates? It disappears from the status page too.`)) deleteMutation.mutate(incident.id); }}
                                    className="p-2 text-slate-400 hover:text-red-400 hover:bg-red-500/10 rounded-lg"
                                    title="Delete"
                                    aria-label={`Delete ${incident.title}`}
                                >
                                    <Trash2 className="w-4 h-4" />
                                </button>
                            )}
                        </div>
                    )}
                </div>
            )}
        </div>
    );

    const open = (together: Incident[]) => together.find((i) => i.status !== 'resolved');

    return (
        <div className="space-y-6 animate-fade-in">
            <div className="flex flex-wrap items-center justify-between gap-4">
                <div>
                    <h1 className="text-2xl font-bold text-white flex items-center gap-3">
                        <AlertTriangle className="w-7 h-7 text-amber-400" />
                        Incidents
                    </h1>
                    <p className="text-slate-400 mt-1">Manage service incidents</p>
                </div>
                {canChange && (
                    <button onClick={() => { setEditing(null); setShowForm(editing !== null || !showForm); }} className="btn-primary flex items-center gap-2">
                        <Plus className="w-4 h-4" />
                        Create Incident
                    </button>
                )}
            </div>

            {(error || loadError) && (
                <div role="alert" className="bg-red-500/10 border border-red-500/30 text-red-400 text-sm rounded-xl px-4 py-3">
                    {error || apiErrorMessage(loadError, 'The incidents could not be loaded')}
                </div>
            )}

            {/* Create / Edit Form */}
            {showForm && (
                <div className="glass-card p-6 animate-slide-up">
                    <div className="flex items-center justify-between mb-4">
                        <h3 className="text-lg font-semibold text-white">{editing ? 'Edit Incident' : 'New Incident'}</h3>
                        <button onClick={closeForm} className="text-slate-400 hover:text-white" aria-label="Close">
                            <X className="w-5 h-5" />
                        </button>
                    </div>
                    <form key={editing?.id ?? 'new'} onSubmit={handleSubmit} className="space-y-4">
                        <div>
                            <label htmlFor="field-title" className="block text-sm font-medium text-slate-300 mb-1">Title</label>
                            <input id="field-title" name="title" className="input-field" placeholder="API experiencing elevated latency" defaultValue={editing?.title} maxLength={500} required />
                        </div>
                        <div>
                            <label htmlFor="field-description" className="block text-sm font-medium text-slate-300 mb-1">Description</label>
                            <textarea id="field-description" name="description" className="input-field min-h-[80px]" placeholder="We are investigating elevated response times..." defaultValue={editing?.description} />
                        </div>
                        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                            <div>
                                <label htmlFor="field-severity" className="block text-sm font-medium text-slate-300 mb-1">Severity</label>
                                <select id="field-severity" name="severity" className="input-field" defaultValue={editing?.severity ?? 'minor'}>
                                    <option value="minor">Minor</option>
                                    <option value="major">Major</option>
                                    <option value="critical">Critical</option>
                                </select>
                            </div>
                            {!editing && (
                                <div>
                                    <label htmlFor="field-status" className="block text-sm font-medium text-slate-300 mb-1">Status</label>
                                    <select id="field-status" name="status" className="input-field" defaultValue="investigating">
                                        <option value="investigating">Investigating</option>
                                        <option value="identified">Identified</option>
                                        <option value="monitoring">Monitoring</option>
                                        <option value="resolved">Resolved</option>
                                    </select>
                                </div>
                            )}
                        </div>
                        {!editing && (
                            <div>
                                <label htmlFor="field-service-id" className="block text-sm font-medium text-slate-300 mb-1">Service</label>
                                <select id="field-service-id" name="service_id" className="input-field" defaultValue="">
                                    <option value="">Not about one service</option>
                                    {services?.map((svc) => <option key={svc.id} value={svc.id}>{svc.name}</option>)}
                                </select>
                                <p className="text-xs text-slate-400 mt-1">An incident of a service that isn’t on the status page isn’t shown there either.</p>
                            </div>
                        )}
                        <button type="submit" className="btn-primary" disabled={saving}>
                            {saving ? 'Saving...' : editing ? 'Save Changes' : 'Create Incident'}
                        </button>
                    </form>
                </div>
            )}

            {/* Incidents List */}
            {isLoading ? (
                <div className="glass-card p-8 text-center text-slate-400">Loading incidents...</div>
            ) : incidents && incidents.length > 0 ? (
                <div className="space-y-4">
                    {byOutage(incidents).map(({ id, incidents: together }) => together.length === 1 ? card(together[0]) : (
                        <section key={id} className="rounded-2xl border border-slate-700/60 p-3 sm:p-4 space-y-3">
                            <div className="flex flex-wrap items-center justify-between gap-2 px-1">
                                <h2 className="font-semibold text-white">{together.length} services failed together</h2>
                                <span className="text-sm text-slate-400">
                                    {together.every((i) => i.status === 'resolved')
                                        ? 'all back'
                                        : `${together.filter((i) => i.status !== 'resolved').length} still down`}
                                </span>
                            </div>
                            {open(together) && <div className="px-1"><TakeIncident incident={open(together)!} /></div>}
                            {together.map((i) => card(i, true))}
                        </section>
                    ))}
                    {hasNextPage && (
                        <button onClick={() => fetchNextPage()} disabled={isFetchingNextPage} className="btn-secondary w-full">
                            {isFetchingNextPage ? 'Loading...' : 'Show older incidents'}
                        </button>
                    )}
                </div>
            ) : !loadError && (
                <div className="glass-card p-8 text-center text-slate-400">
                    No incidents recorded. All systems operational!
                </div>
            )}
        </div>
    );
}
