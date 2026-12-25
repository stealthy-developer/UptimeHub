'use client';

import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { getAdminServices, getAdminAgents, getContainers, createService, updateService, deleteService, apiErrorMessage } from '@/lib/api';
import { useCanChange } from '@/lib/useMe';
import type { Service, ServiceType, Agent, ContainersResponse } from '@/types';
import { useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { formatDistanceToNow } from 'date-fns';
import ConfigFile from '@/components/ConfigFile';
import UnwatchedContainers from '@/components/UnwatchedContainers';
import AnswerFields from '@/components/AnswerFields';
import BulkEdit from '@/components/BulkEdit';
import DNSFields from '@/components/DNSFields';
import PlaceFields from '@/components/PlaceFields';
import Unheard from '@/components/Unheard';
import { headersFrom } from '@/lib/answers';
import { listText } from '@/lib/places';
import { isJob, lateText, spanText, toSpan, units } from '@/lib/jobs';
import { Server, Plus, Trash2, Pencil, Eye, EyeOff, X } from 'lucide-react';

// What the address of each type of check looks like
const addressFields: Record<ServiceType, { label: string; placeholder: string }> = {
    http: { label: 'URL', placeholder: 'https://api.example.com/health' },
    tcp: { label: 'Address (Host:Port)', placeholder: 'redis.default.svc:6379' },
    dns: { label: 'Domain name', placeholder: 'example.com' },
    ping: { label: 'Host', placeholder: '192.168.1.1' },
    container: { label: 'Container name', placeholder: 'postgres' },
    heartbeat: { label: '', placeholder: '' }, // a job has no address: it calls UptimeHub
};

// Checks with a response time, which can be too long
const timed = (type: ServiceType): type is 'http' | 'tcp' | 'ping' => type === 'http' || type === 'tcp' || type === 'ping';

export default function ServicesPage() {
    const queryClient = useQueryClient();
    const router = useRouter();
    const canChange = useCanChange();
    const [showForm, setShowForm] = useState(false);
    const [editing, setEditing] = useState<Service | null>(null);
    const [checkType, setCheckType] = useState<ServiceType>('http');
    const [error, setError] = useState('');
    const [picked, setPicked] = useState<string[]>([]);

    const { data: services, isLoading } = useQuery<Service[]>({
        queryKey: ['admin-services'],
        queryFn: () => getAdminServices().then((r) => r.data),
    });

    const { data: agents } = useQuery<Agent[]>({
        queryKey: ['admin-agents'],
        queryFn: () => getAdminAgents().then((r) => r.data),
    });

    const { data: containers } = useQuery<ContainersResponse>({
        queryKey: ['admin-containers'],
        queryFn: () => getContainers().then((r) => r.data),
    });

    const refresh = () => {
        queryClient.invalidateQueries({ queryKey: ['admin-services'] });
        queryClient.invalidateQueries({ queryKey: ['admin-containers'] });
    };
    const closeForm = () => {
        setShowForm(false);
        setEditing(null);
    };
    const onSaved = () => {
        refresh();
        closeForm();
        setError('');
    };
    const onError = (err: unknown) => setError(apiErrorMessage(err));

    const createMutation = useMutation({
        mutationFn: (data: Record<string, unknown>) => createService(data),
        onSuccess: (res) => {
            onSaved();
            // Its page has the address that the job has to call
            if (isJob(res.data)) router.push(`/admin/services/detail?id=${res.data.id}`);
        },
        onError,
    });

    const updateMutation = useMutation({
        mutationFn: ({ id, data }: { id: string; data: Record<string, unknown> }) => updateService(id, data),
        onSuccess: onSaved,
        onError,
    });

    const deleteMutation = useMutation({
        mutationFn: (id: string) => deleteService(id),
        onSuccess: () => {
            refresh();
        },
        onError,
    });

    const openCreate = () => {
        setEditing(null);
        setCheckType('http');
        setShowForm(true);
    };

    const openEdit = (svc: Service) => {
        setEditing(svc);
        setCheckType(svc.type || 'http');
        setShowForm(true);
        setError('');
    };

    const handleSubmit = (e: React.FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        const formData = new FormData(e.currentTarget);
        if (checkType === 'heartbeat') {
            const seconds = (name: string) => Number(formData.get(name)) * Number(formData.get(`${name}_unit`));
            const job = {
                name: formData.get('name'),
                group_name: formData.get('group_name'),
                is_public: formData.get('is_public') === 'on',
                job_every: seconds('job_every'),
                job_grace: seconds('job_grace'),
            };
            if (editing) updateMutation.mutate({ id: editing.id, data: job });
            else createMutation.mutate({ ...job, type: 'heartbeat' });
            return;
        }
        const data: Record<string, unknown> = {
            name: formData.get('name'),
            group_name: formData.get('group_name'),
            check_interval: Number(formData.get('check_interval')) || 30,
            timeout: Number(formData.get('timeout')) || 10,
            retries: Number(formData.get('retries')) || 3,
            failure_threshold: Number(formData.get('failure_threshold')) || 3,
            is_public: formData.get('is_public') === 'on',
        };
        if (checkType === 'http') {
            const text = (name: string) => formData.getAll(name).map(String);
            const { headers, missing } = headersFrom(text('header_name'), text('header_value'), editing?.header_names);
            if (missing) {
                setError(missing);
                return;
            }
            data.expect_text = formData.get('expect_text');
            data.status_codes = formData.get('status_codes');
            data.headers = headers;
        }
        if (checkType === 'dns') {
            data.dns_record = formData.get('dns_record');
            data.expect_text = formData.get('expect_text');
        }
        // Without the agents, the form doesn't know the places
        if (agents && checkType !== 'container') data.also_from = formData.getAll('also_from');
        if (timed(checkType)) data.slow_ms = Number(formData.get('slow_ms')) || 0;
        // Discovered services get their type and address from the cluster
        if (!editing || editing.source !== 'discovered') {
            data.type = formData.get('type');
            data.url = formData.get('url');
        }
        if (editing) {
            // Empty while a service whose agent group was deleted has no new agent
            const agentId = formData.get('agent_id');
            if (agentId) data.agent_id = agentId;
            updateMutation.mutate({ id: editing.id, data });
        } else {
            createMutation.mutate({ ...data, agent_id: formData.get('agent_id') });
        }
    };

    const discovered = editing?.source === 'discovered';
    const job = checkType === 'heartbeat';
    // New services are checked by the server itself unless an agent is picked
    const builtIn = agents?.find((a) => a.built_in && a.status !== 'inactive');
    // What is in the file can't be changed here. A deleted one may still be picked.
    const pickable = services?.filter((s) => s.source !== 'file').map((s) => s.id) ?? [];
    const chosen = picked.filter((id) => pickable.includes(id));
    const saving = createMutation.isPending || updateMutation.isPending;

    return (
        <div className="space-y-6 animate-fade-in">
            <div className="flex flex-wrap items-center justify-between gap-4">
                <div>
                    <h1 className="text-2xl font-bold text-white flex items-center gap-3">
                        <Server className="w-7 h-7 text-brand-400" />
                        Services
                    </h1>
                    <p className="text-slate-400 mt-1">Manage monitored endpoints</p>
                </div>
                {canChange && (
                    <button onClick={openCreate} className="btn-primary flex items-center gap-2">
                        <Plus className="w-4 h-4" />
                        Add Service
                    </button>
                )}
            </div>

            {error && (
                <div className="bg-red-500/10 border border-red-500/30 text-red-400 text-sm rounded-xl px-4 py-3">{error}</div>
            )}

            {/* Create / Edit Form */}
            {showForm && (
                <div className="glass-card p-6 animate-slide-up">
                    <div className="flex items-center justify-between mb-4">
                        <h3 className="text-lg font-semibold text-white">{editing ? `Edit ${editing.name}` : 'New Service'}</h3>
                        <button onClick={closeForm} className="text-slate-400 hover:text-white" aria-label="Close">
                            <X className="w-5 h-5" />
                        </button>
                    </div>
                    {discovered && (
                        <p className="text-sm text-slate-400 mb-4">
                            {editing?.discovery_key?.startsWith('docker/')
                                ? 'This service was found in Docker, so its type and address come from the container’s labels.'
                                : 'This service was discovered in the cluster, so its type and address come from Kubernetes.'}
                        </p>
                    )}
                    <form key={editing?.id ?? 'new'} onSubmit={handleSubmit} className="grid grid-cols-1 md:grid-cols-2 gap-4">
                        <div>
                            <label htmlFor="field-type" className="block text-sm font-medium text-slate-300 mb-1">Check Type</label>
                            <select id="field-type"
                                name="type"
                                className="input-field appearance-none"
                                value={checkType}
                                onChange={(e) => setCheckType(e.target.value as ServiceType)}
                                disabled={discovered || (editing !== null && job)}
                                required
                            >
                                <option value="http">HTTP / HTTPS</option>
                                <option value="tcp">TCP Port</option>
                                <option value="dns">DNS record</option>
                                <option value="ping">Ping</option>
                                {(containers?.connected || checkType === 'container') && <option value="container">Docker container</option>}
                                {(!editing || job) && builtIn && <option value="heartbeat">Scheduled job (cron, backup)</option>}
                            </select>
                        </div>
                        <div>
                            <label htmlFor="field-name" className="block text-sm font-medium text-slate-300 mb-1">Name</label>
                            <input id="field-name" name="name" className="input-field" placeholder="My Service" defaultValue={editing?.name} required />
                        </div>
                        {job && (
                            <>
                                <SpanField name="job_every" label="It runs every" seconds={editing?.job_every ?? 86400} />
                                <SpanField name="job_grace" label="It may be late by" seconds={editing?.job_grace ?? 3600} />
                            </>
                        )}
                        {!job && <div>
                            <label htmlFor="field-url" className="block text-sm font-medium text-slate-300 mb-1">
                                {addressFields[checkType].label}
                            </label>
                            <input id="field-url"
                                name="url"
                                className="input-field"
                                placeholder={addressFields[checkType].placeholder}
                                defaultValue={editing?.url}
                                disabled={discovered}
                                required
                            />
                        </div>}
                        {!discovered && !job && (
                            <div>
                                <label htmlFor="field-agent-id" className="block text-sm font-medium text-slate-300 mb-1">Checked by</label>
                                <select id="field-agent-id"
                                    // Agents may load after the form opens
                                    key={agents ? 'loaded' : 'loading'}
                                    name="agent_id"
                                    className="input-field appearance-none"
                                    defaultValue={(editing ? editing.agent_id : builtIn?.id) ?? ''}
                                    required={!editing}
                                >
                                    {!editing?.agent_id && <option value="">Select an Agent</option>}
                                    {builtIn && <option value={builtIn.id}>This server (built-in)</option>}
                                    {agents?.filter((a) => a.id !== builtIn?.id).map((agent) => (
                                        <option key={agent.id} value={agent.id}>
                                            {agent.built_in ? 'This server (built-in checks are off)' : `${agent.name} (${agent.group?.name || 'Unknown Group'})`}
                                        </option>
                                    ))}
                                </select>
                                <p className="text-xs text-slate-400 mt-1">
                                    {checkType === 'container'
                                        ? 'Up while it runs and its health check, if it has one, passes. Only this server can check it.'
                                        : 'Pick an agent for an address that only its cluster can reach.'}
                                </p>
                            </div>
                        )}
                        <div>
                            <label htmlFor="field-group-name" className="block text-sm font-medium text-slate-300 mb-1">Group</label>
                            <input id="field-group-name" name="group_name" className="input-field" placeholder="Production" defaultValue={editing?.group_name} />
                        </div>
                        {!job && <>
                        <div>
                            <label htmlFor="field-check-interval" className="block text-sm font-medium text-slate-300 mb-1">Check Interval (s)</label>
                            <input id="field-check-interval" name="check_interval" type="number" min={5} max={86400} className="input-field" defaultValue={editing?.check_interval ?? 30} />
                        </div>
                        <div>
                            <label htmlFor="field-timeout" className="block text-sm font-medium text-slate-300 mb-1">Timeout (s)</label>
                            <input id="field-timeout" name="timeout" type="number" min={1} max={300} className="input-field" defaultValue={editing?.timeout ?? 10} />
                        </div>
                        <div>
                            <label htmlFor="field-retries" className="block text-sm font-medium text-slate-300 mb-1">Retries</label>
                            <input id="field-retries" name="retries" type="number" min={1} max={10} className="input-field" defaultValue={editing?.retries || 3} />
                        </div>
                        <div>
                            <label htmlFor="field-failure-threshold" className="block text-sm font-medium text-slate-300 mb-1">Failure Threshold</label>
                            <input id="field-failure-threshold" name="failure_threshold" type="number" min={1} max={100} className="input-field" defaultValue={editing?.failure_threshold ?? 3} />
                        </div>
                        </>}
                        <div className="flex items-center gap-3 pt-6">
                            <input
                                id="is_public"
                                name="is_public"
                                type="checkbox"
                                key={job ? 'job' : 'check'}
                                defaultChecked={editing ? editing.is_public : !job}
                                className="w-4 h-4 rounded border-slate-600 text-brand-500 focus:ring-brand-500"
                            />
                            <label htmlFor="is_public" className="text-sm text-slate-300">Show on public status page</label>
                        </div>
                        {agents && !job && checkType !== 'container' && <PlaceFields service={editing} agents={agents} />}
                        {timed(checkType) && <AnswerFields key={checkType} service={editing} type={checkType} agents={agents} />}
                        {checkType === 'dns' && <DNSFields service={editing} agents={agents} />}
                        {job && !editing && (
                            <p className="md:col-span-2 text-sm text-slate-400">
                                The job calls an address of its own when it is done. You get that address in the next step. If the call doesn’t come in time, or says that
                                the job failed, you get an alert.
                            </p>
                        )}
                        <div className="md:col-span-2">
                            <button type="submit" className="btn-primary" disabled={saving}>
                                {saving ? 'Saving...' : editing ? 'Save Changes' : 'Create Service'}
                            </button>
                        </div>
                    </form>
                </div>
            )}

            {canChange && containers && containers.unwatched.length > 0 && builtIn && (
                <UnwatchedContainers containers={containers.unwatched} agentId={builtIn.id} onWatched={refresh} />
            )}

            <Unheard />

            <ConfigFile />

            {canChange && chosen.length > 0 && (
                <BulkEdit
                    ids={chosen}
                    agents={agents}
                    groups={[...new Set(services?.map((s) => s.group_name).filter(Boolean))]}
                    onDone={refresh}
                    onClear={() => setPicked([])}
                />
            )}

            {/* Services Table */}
            <div className="glass-card overflow-hidden">
                {isLoading ? (
                    <div className="p-8 text-center text-slate-400">Loading services...</div>
                ) : services && services.length > 0 ? (
                    <table className="w-full">
                        <thead>
                            <tr className="border-b border-slate-700/50">
                                <th className="text-left py-4 px-4 lg:px-6 text-xs font-semibold text-slate-400 uppercase tracking-wider">
                                    <span className="flex items-center gap-3">
                                        {canChange && pickable.length > 1 && (
                                            <input
                                                type="checkbox"
                                                aria-label="Pick all services"
                                                checked={chosen.length === pickable.length}
                                                ref={(box) => { if (box) box.indeterminate = chosen.length > 0 && chosen.length < pickable.length; }}
                                                onChange={(e) => setPicked(e.target.checked ? pickable : [])}
                                                className="w-4 h-4 [color-scheme:dark] rounded border-slate-600 text-brand-500 focus:ring-brand-500"
                                            />
                                        )}
                                        Service
                                    </span>
                                </th>
                                <th className="hidden md:table-cell text-left py-4 px-4 lg:px-6 text-xs font-semibold text-slate-400 uppercase tracking-wider">URL</th>
                                <th className="hidden md:table-cell text-left py-4 px-4 lg:px-6 text-xs font-semibold text-slate-400 uppercase tracking-wider">Group</th>
                                <th className="hidden sm:table-cell text-left py-4 px-4 lg:px-6 text-xs font-semibold text-slate-400 uppercase tracking-wider">Status</th>
                                <th className="hidden md:table-cell text-left py-4 px-4 lg:px-6 text-xs font-semibold text-slate-400 uppercase tracking-wider">Interval</th>
                                {canChange && <th className="text-right py-4 px-4 lg:px-6 text-xs font-semibold text-slate-400 uppercase tracking-wider">Actions</th>}
                            </tr>
                        </thead>
                        <tbody className="divide-y divide-slate-700/30">
                            {services.map((svc) => (
                                <tr key={svc.id} className="hover:bg-slate-800/30 transition-colors">
                                    <td className="py-4 px-4 lg:px-6">
                                        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                                            {canChange && pickable.length > 1 && (
                                                <input
                                                    type="checkbox"
                                                    aria-label={`Pick ${svc.name}`}
                                                    disabled={svc.source === 'file'}
                                                    checked={chosen.includes(svc.id)}
                                                    onChange={(e) => setPicked(e.target.checked ? [...chosen, svc.id] : chosen.filter((id) => id !== svc.id))}
                                                    className="w-4 h-4 shrink-0 [color-scheme:dark] rounded border-slate-600 text-brand-500 focus:ring-brand-500 disabled:opacity-30"
                                                />
                                            )}
                                            <span className={`status-dot-${svc.status} shrink-0`} title={svc.status} />
                                            <Link href={`/admin/services/detail?id=${svc.id}`} className="font-medium text-white hover:text-brand-300 hover:underline underline-offset-4">
                                                {svc.name}
                                            </Link>
                                            {svc.source === 'discovered' && (
                                                <span className="hidden sm:inline text-[10px] uppercase tracking-wide text-slate-500 border border-slate-700 rounded px-1.5 py-0.5">discovered</span>
                                            )}
                                            {svc.source === 'file' && (
                                                <span className="hidden sm:inline text-[10px] uppercase tracking-wide text-slate-500 border border-slate-700 rounded px-1.5 py-0.5" title="Set up in the file, so change it there">file</span>
                                            )}
                                            {svc.failing_from && (
                                                <span className="text-[10px] uppercase tracking-wide text-amber-400 border border-amber-500/30 rounded px-1.5 py-0.5">
                                                    not from {listText(svc.failing_from)}
                                                </span>
                                            )}
                                            {!svc.agent_id && (
                                                <span className="text-[10px] uppercase tracking-wide text-amber-400 border border-amber-500/30 rounded px-1.5 py-0.5" title="No agent checks this service. Edit it to pick one.">no agent</span>
                                            )}
                                        </div>
                                        <p className="sm:hidden text-xs text-slate-400 mt-1 pl-[1.375rem]">
                                            {svc.status}{svc.group_name && ` · ${svc.group_name}`}
                                        </p>
                                    </td>
                                    <td className="hidden md:table-cell py-4 px-4 lg:px-6 text-sm text-slate-400">
                                        <span className="px-2 py-0.5 bg-slate-700/50 rounded text-xs uppercase mr-2 border border-slate-600/50">
                                            {isJob(svc) ? 'job' : svc.type === 'dns' ? `dns ${svc.dns_record}` : svc.type || 'http'}
                                        </span>
                                        {isJob(svc)
                                            ? svc.last_ping_at ? `Last report ${formatDistanceToNow(new Date(svc.last_ping_at), { addSuffix: true })}` : 'Waits for its first report'
                                            : svc.url.length > 40 ? svc.url.slice(0, 40) + '...' : svc.url}
                                    </td>
                                    <td className="hidden md:table-cell py-4 px-4 lg:px-6 text-sm text-slate-400">{svc.group_name || '—'}</td>
                                    <td className="hidden sm:table-cell py-4 px-4 lg:px-6">
                                        <span className={`status-badge status-${svc.status}`}>{svc.status === 'degraded' && svc.slow_since ? 'slow' : svc.status}</span>
                                    </td>
                                    <td className="hidden md:table-cell py-4 px-4 lg:px-6 text-sm text-slate-400 whitespace-nowrap" title={isJob(svc) ? `May be ${lateText(svc.job_grace ?? 0)} late` : undefined}>
                                        {isJob(svc) ? `every ${spanText(svc.job_every ?? 0)}` : <span className="font-mono">{svc.check_interval}s</span>}
                                    </td>
                                    {canChange && svc.source === 'file' && <td />}
                                    {canChange && svc.source !== 'file' && <td className="py-4 px-4 lg:px-6 text-right whitespace-nowrap">
                                        <button
                                            onClick={() => updateMutation.mutate({ id: svc.id, data: { is_public: !svc.is_public } })}
                                            className={`p-2 rounded-lg transition-colors ${svc.is_public ? 'text-brand-400 hover:bg-brand-500/10' : 'text-slate-500 hover:text-white hover:bg-slate-700/50'}`}
                                            title={svc.is_public ? 'Public: click to hide from the status page' : 'Private: click to show on the status page'}
                                        >
                                            {svc.is_public ? <Eye className="w-4 h-4" /> : <EyeOff className="w-4 h-4" />}
                                        </button>
                                        <button
                                            onClick={() => openEdit(svc)}
                                            className="p-2 text-slate-400 hover:text-white hover:bg-slate-700/50 rounded-lg transition-colors"
                                            title="Edit"
                                        >
                                            <Pencil className="w-4 h-4" />
                                        </button>
                                        <button
                                            onClick={() => { if (confirm('Delete this service?')) deleteMutation.mutate(svc.id); }}
                                            className="p-2 text-slate-400 hover:text-red-400 hover:bg-red-500/10 rounded-lg transition-colors"
                                            title="Delete"
                                        >
                                            <Trash2 className="w-4 h-4" />
                                        </button>
                                    </td>}
                                </tr>
                            ))}
                        </tbody>
                    </table>
                ) : (
                    <div className="p-8 text-center text-slate-400">
                        {canChange ? 'Nothing is being checked yet. Click “Add Service” and enter an address to start.' : 'Nothing is being checked yet.'}
                    </div>
                )}
            </div>
        </div>
    );
}

// SpanField asks for a time as a number and a unit
function SpanField({ name, label, seconds }: { name: string; label: string; seconds: number }) {
    const span = toSpan(seconds);
    return (
        <div>
            <label htmlFor={`field-${name}`} className="block text-sm font-medium text-slate-300 mb-1">{label}</label>
            <div className="flex gap-2">
                <input id={`field-${name}`} name={name} type="number" min={1} max={9999} className="input-field" defaultValue={span.amount} required />
                <select name={`${name}_unit`} aria-label={`${label}: unit`} className="input-field appearance-none" defaultValue={span.unit}>
                    {units.map((u) => <option key={u.name} value={u.seconds}>{u.name}</option>)}
                </select>
            </div>
        </div>
    );
}
