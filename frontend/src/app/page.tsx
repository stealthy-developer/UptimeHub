'use client';

import { useQuery } from '@tanstack/react-query';
import { getStatus, getPublicIncidents, getMaintenance } from '@/lib/api';
import type { ServiceStatus, Incident, MaintenanceWindow, UptimeDayStatus } from '@/types';
import Logo from '@/components/Logo';
import { overall, siteName } from '@/lib/site';
import { useSite } from '@/lib/useSite';
import { repeatText } from '@/lib/answers';
import { formatMs, sparkline } from '@/lib/chart';
import { AlertTriangle, CheckCircle2, XCircle, Clock, Mail, Rss, Wrench } from 'lucide-react';

export default function StatusPage() {
    const site = useSite('Status');
    const { data: services, isLoading: servicesLoading, isError, dataUpdatedAt } = useQuery<ServiceStatus[]>({
        queryKey: ['status'],
        queryFn: () => getStatus().then((r) => r.data),
    });

    const { data: incidents } = useQuery<Incident[]>({
        queryKey: ['incidents'],
        queryFn: () => getPublicIncidents().then((r) => r.data),
    });

    const { data: maintenance } = useQuery<MaintenanceWindow[]>({
        queryKey: ['maintenance'],
        queryFn: () => getMaintenance().then((r) => r.data),
    });

    const activeIncidents = incidents?.filter((i) => i.status !== 'resolved') || [];
    const recentIncidents = incidents?.filter((i) => i.status === 'resolved').slice(0, 10) || [];

    // Group services by group_name
    const groupedServices = services?.reduce(
        (acc, svc) => {
            const group = svc.group_name || 'Services';
            if (!acc[group]) acc[group] = [];
            acc[group].push(svc);
            return acc;
        },
        {} as Record<string, ServiceStatus[]>
    );

    // Overall status
    const overallStatus = services ? overall(services.map((s) => s.status), activeIncidents.length) : 'unknown';

    return (
        <div className="min-h-screen">
            {/* Header */}
            <header className="border-b border-slate-800">
                <div className="max-w-4xl mx-auto px-6 py-6 flex items-center justify-between">
                    <div className="flex items-center gap-3 min-w-0">
                        {site?.homepage ? <a href={site.homepage}><Logo site={site} /></a> : <Logo site={site} />}
                        <h1 className="text-xl font-bold text-white truncate">{siteName(site)}</h1>
                    </div>
                    <div className="flex items-center gap-4 shrink-0">
                        {site?.emails && (
                            <a href="/subscribe" aria-label="Get news by email" className="text-sm text-slate-200 border border-slate-700 hover:border-slate-500 rounded-lg px-3 py-1.5 inline-flex items-center gap-1.5 transition-colors">
                                <Mail className="w-4 h-4" /> <span className="hidden sm:inline">Get news by email</span>
                            </a>
                        )}
                        <a
                            href="/admin/login"
                            className="text-sm text-slate-500 hover:text-slate-300 transition-colors"
                        >
                            Admin
                        </a>
                    </div>
                </div>
            </header>

            <main className="max-w-4xl mx-auto px-6 py-10 space-y-10 animate-fade-in">
                {site?.description && <p className="text-slate-300 text-center whitespace-pre-line">{site.description}</p>}

                {/* Overall Status Banner */}
                <div className="glass-card p-8 text-center" style={site?.color ? { borderTop: `3px solid ${site.color}` } : undefined}>
                    {servicesLoading ? (
                        <div className="flex items-center justify-center gap-3">
                            <div className="w-5 h-5 border-2 border-brand-500 border-t-transparent rounded-full animate-spin" />
                            <span className="text-slate-400">Loading status...</span>
                        </div>
                    ) : (
                        <>
                            <div className="flex items-center justify-center gap-3 mb-2">
                                {overallStatus === 'operational' && (
                                    <CheckCircle2 className="w-8 h-8 text-emerald-400" />
                                )}
                                {overallStatus === 'outage' && (
                                    <XCircle className="w-8 h-8 text-red-400" />
                                )}
                                {(overallStatus === 'degraded' || overallStatus === 'incident') && (
                                    <AlertTriangle className="w-8 h-8 text-amber-400" />
                                )}
                            </div>
                            <h2 className="text-2xl font-bold">
                                {overallStatus === 'operational' && 'All Systems Operational'}
                                {overallStatus === 'outage' && 'Service Outage Detected'}
                                {overallStatus === 'degraded' && 'Partial Service Degradation'}
                                {overallStatus === 'incident' && 'There Is an Open Incident'}
                                {overallStatus === 'unknown' && 'Status Unknown'}
                                {overallStatus === 'empty' && 'No services here yet'}
                            </h2>
                            <p className="text-slate-400 mt-1 text-sm">
                                {dataUpdatedAt > 0 && `Last updated: ${new Date(dataUpdatedAt).toLocaleTimeString()}`}
                                {isError && ' (can’t reach the server right now)'}
                            </p>
                        </>
                    )}
                </div>

                {/* Active Incidents */}
                {activeIncidents.length > 0 && (
                    <section>
                        <h3 className="text-lg font-semibold text-white mb-4 flex items-center gap-2">
                            <AlertTriangle className="w-5 h-5 text-amber-400" />
                            Active Incidents
                        </h3>
                        <div className="space-y-3">
                            {activeIncidents.map((incident) => (
                                <div key={incident.id} className="glass-card p-5 border-l-4 border-l-amber-500">
                                    <div className="flex items-start justify-between">
                                        <div>
                                            <h4 className="font-semibold text-white">{incident.title}</h4>
                                            <p className="text-sm text-slate-400 mt-1">{incident.description}</p>
                                        </div>
                                        <span className={`status-badge status-${incident.severity === 'critical' ? 'down' : incident.severity === 'major' ? 'degraded' : 'partial'}`}>
                                            {incident.severity}
                                        </span>
                                    </div>
                                    {incident.updates && incident.updates.length > 0 && (
                                        <div className="mt-4 space-y-2 border-t border-slate-700/50 pt-3">
                                            {incident.updates.map((update) => (
                                                <div key={update.id} className="flex gap-3 text-sm">
                                                    <span className="text-slate-500 whitespace-nowrap font-mono text-xs mt-0.5">
                                                        {new Date(update.created_at).toLocaleString()}
                                                    </span>
                                                    <span className="text-slate-300">{update.message}</span>
                                                </div>
                                            ))}
                                        </div>
                                    )}
                                </div>
                            ))}
                        </div>
                    </section>
                )}

                {/* Maintenance */}
                {maintenance && maintenance.length > 0 && (
                    <section>
                        <h3 className="text-lg font-semibold text-white mb-4 flex items-center gap-2">
                            <Wrench className="w-5 h-5 text-blue-400" />
                            Scheduled Maintenance
                        </h3>
                        <div className="space-y-3">
                            {maintenance.map((m) => (
                                <div key={m.id} className="glass-card p-5 border-l-4 border-l-blue-500">
                                    <h4 className="font-semibold text-white">{m.title}</h4>
                                    <p className="text-sm text-slate-400 mt-1">{m.description}</p>
                                    <p className="text-xs text-slate-500 mt-2 font-mono">
                                        {new Date(m.scheduled_start).toLocaleString()} — {new Date(m.scheduled_end).toLocaleString()}
                                        {m.repeats && `, ${repeatText(m.repeats)}`}
                                    </p>
                                </div>
                            ))}
                        </div>
                    </section>
                )}

                {/* Service Groups */}
                {groupedServices &&
                    Object.entries(groupedServices).map(([group, svcs]) => (
                        <section key={group} className="animate-slide-up">
                            <h3 className="text-lg font-semibold text-white mb-4">{group}</h3>
                            <div className="glass-card divide-y divide-slate-700/50">
                                {svcs.map((svc) => (
                                    <div key={svc.id} className="p-5">
                                        <div className="flex items-center justify-between gap-4">
                                            <div className="flex items-center gap-3 min-w-0">
                                                <span className={`status-dot-${svc.status} shrink-0`} />
                                                <span className="font-medium text-white break-words min-w-0">{svc.name}</span>
                                            </div>
                                            <div className="flex items-center gap-4 shrink-0">
                                                <div className="hidden sm:block">
                                                    <UptimeBars history={svc.history} days={90} className="flex gap-px" bar="w-1 h-8" />
                                                    <ResponseTimes times={svc.response_times} />
                                                </div>
                                                <div className="text-right w-28 shrink-0">
                                                    <span className={`status-badge status-${svc.status}`}>
                                                        {svc.status}
                                                    </span>
                                                    <p className="text-xs text-slate-500 mt-1 font-mono whitespace-nowrap">
                                                        {svc.uptime_pct === null ? 'No data yet' : `${svc.uptime_pct.toFixed(2)}% uptime`}
                                                    </p>
                                                    {svc.response_ms !== undefined && (
                                                        <p className="text-xs text-slate-500 mt-1 font-mono whitespace-nowrap" title="Average response time of the last 24 hours">{formatMs(svc.response_ms)}</p>
                                                    )}
                                                </div>
                                            </div>
                                        </div>
                                        <UptimeBars history={svc.history} days={30} className="flex sm:hidden gap-0.5 mt-3" bar="flex-1 max-w-3 h-6" />
                                    </div>
                                ))}
                            </div>
                        </section>
                    ))}

                {/* Recent Incidents */}
                {recentIncidents.length > 0 && (
                    <section>
                        <h3 className="text-lg font-semibold text-white mb-4 flex items-center gap-2">
                            <Clock className="w-5 h-5 text-slate-400" />
                            Past Incidents
                        </h3>
                        <div className="space-y-3">
                            {recentIncidents.map((incident) => (
                                <div key={incident.id} className="glass-card p-5">
                                    <div className="flex items-start justify-between">
                                        <div>
                                            <h4 className="font-medium text-white">{incident.title}</h4>
                                            <p className="text-xs text-slate-500 mt-1 font-mono">
                                                {new Date(incident.started_at).toLocaleDateString()} —{' '}
                                                {incident.resolved_at
                                                    ? new Date(incident.resolved_at).toLocaleDateString()
                                                    : 'Ongoing'}
                                            </p>
                                        </div>
                                        <span className="status-badge status-up">Resolved</span>
                                    </div>
                                </div>
                            ))}
                        </div>
                    </section>
                )}

                {/* Footer */}
                <footer className="text-center py-8 border-t border-slate-800">
                    <p className="mb-3">
                        <a href={`${process.env.NEXT_PUBLIC_API_URL || ''}/feed.atom`} className="text-sm text-slate-400 hover:text-white inline-flex items-center gap-1.5">
                            <Rss className="w-4 h-4" /> Follow incidents by feed
                        </a>
                    </p>
                    {site?.copy_url && (
                        <p className="mb-3 text-sm text-slate-400">
                            If this page doesn’t open one day, <a href={site.copy_url} className="underline hover:text-white">this copy of it</a> still does.
                        </p>
                    )}
                    <p className="text-sm text-slate-500">
                        Powered by <span className="text-brand-400 font-semibold">UptimeHub</span>
                    </p>
                </footer>
            </main>
        </div>
    );
}

// ResponseTimes is a line of the last 24 hours
function ResponseTimes({ times }: { times?: (number | null)[] }) {
    const known = times?.filter((ms) => ms !== null) ?? [];
    if (!times || known.length < 2) return null;
    return (
        <svg viewBox="-2 -2 453 24" className="w-full h-6 mt-2" role="img" aria-label={`Response times of the last 24 hours: ${formatMs(Math.min(...known))} to ${formatMs(Math.max(...known))}`}>
            <path d={sparkline(times, 449, 20)} fill="none" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" className="stroke-slate-400" />
        </svg>
    );
}

// UptimeBars has a bar for each of the last days. A phone has room for a month.
function UptimeBars({ history, days, className, bar }: { history?: UptimeDayStatus[]; days: number; className: string; bar: string }) {
    if (!history || history.length === 0) return null;
    const shown = history.slice(-days);
    const good = shown.filter((day) => day.uptime_pct >= 99).length;
    return (
        <div className={className} role="img" aria-label={`Uptime of the last ${shown.length} days: ${good} of them at 99% or more`}>
            {shown.map((day) => (
                <div
                    key={day.date}
                    className={`uptime-bar ${bar} ${day.uptime_pct >= 99 ? 'bg-emerald-500' : day.uptime_pct >= 95 ? 'bg-amber-500' : 'bg-red-500'}`}
                    title={`${day.date}: ${day.uptime_pct}%`}
                />
            ))}
        </div>
    );
}
