'use client';

import { Suspense, useState } from 'react';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { ArrowLeft, Bell, BellOff, Eye, EyeOff, Globe, Lock } from 'lucide-react';
import { apiErrorMessage, getAdminService, getNotificationChannels } from '@/lib/api';
import { formatMs } from '@/lib/chart';
import { certificateText, changeBefore, changeText, domainText } from '@/lib/outages';
import { badgeMarkdown } from '@/lib/site';
import { listText, placeName, placesText } from '@/lib/places';
import { hears } from '@/lib/scope';
import { crontabLine, isJob, lateText, spanText } from '@/lib/jobs';
import type { CheckDetail, NotificationChannel, Service, ServiceDetail } from '@/types';
import CopyField from '@/components/CopyField';
import ResponseTimeChart from '@/components/ResponseTimeChart';
import TakeIncident from '@/components/TakeIncident';

const ranges = [
    { hours: 3, label: '3 hours' },
    { hours: 24, label: '24 hours' },
    { hours: 168, label: '7 days' },
    { hours: 720, label: '30 days' },
    { hours: 2160, label: '90 days' },
];

const statusText: Record<string, string> = {
    up: 'Answering normally.',
    degraded: 'Failing, but not yet often enough in a row to count as down.',
    down: 'Not answering.',
    unknown: 'Nobody is checking this service right now.',
};

const pingStatusText: Record<string, string> = {
    ...statusText,
    unknown: 'Nobody is checking this service right now, or its agent may not send pings.',
};

const jobStatusText: Record<string, string> = {
    up: 'The last run went well, and the next one isn’t due yet.',
    down: 'The job is late, or its last run failed.',
    unknown: 'Waiting for the first report.',
};

const dnsStatusText: Record<string, string> = {
    up: 'The record is there.',
    degraded: statusText.degraded,
    down: 'The record isn’t what it should be.',
    unknown: statusText.unknown,
};

const formatTime = (iso: string) =>
    new Date(iso).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' });

const formatUptime = (pct: number | null) => (pct === null ? 'No data yet' : `${pct.toFixed(2)}%`);

// The service is in the address as ?id=, because the built pages are files:
// there can't be one for every service.
export default function ServicePage() {
    return (
        <Suspense>
            <ServiceView />
        </Suspense>
    );
}

function ServiceView() {
    const id = useSearchParams().get('id') ?? '';
    const [hours, setHours] = useState(24);

    const { data, isLoading, error } = useQuery<ServiceDetail>({
        queryKey: ['admin-service', id, hours],
        queryFn: () => getAdminService(id, hours).then((r) => r.data),
        refetchInterval: 30_000,
        placeholderData: keepPreviousData, // keep the page while the range changes
    });

    const back = (
        <Link href="/admin/services" className="inline-flex items-center gap-2 text-sm text-slate-400 hover:text-white">
            <ArrowLeft className="w-4 h-4" /> All services
        </Link>
    );

    if (isLoading) return <div className="glass-card p-8 text-center text-slate-400">Loading service...</div>;
    if (!data) {
        return (
            <div className="space-y-4">
                {back}
                <div className="bg-red-500/10 border border-red-500/30 text-red-400 text-sm rounded-xl px-4 py-3">
                    {apiErrorMessage(error, 'This service could not be loaded')}
                </div>
            </div>
        );
    }

    const { service, last_check: last, uptime } = data;
    const lastFailure: CheckDetail | undefined = data.failures[0];
    const failing = last !== null && !last.is_up;
    const job = isJob(service);
    const dns = service.type === 'dns';
    const texts = job ? jobStatusText : dns ? dnsStatusText : service.type === 'ping' ? pingStatusText : statusText;
    const slow = service.status === 'degraded' && Boolean(service.slow_since) && !failing;
    const expects = [
        service.expect_text && `must ${dns ? 'say' : 'have'} “${service.expect_text}”`,
        service.status_codes && `accepts ${service.status_codes}`,
        service.header_names && `sends ${service.header_names.join(', ')}`,
        service.slow_ms > 0 && `slow from ${formatMs(service.slow_ms)}`,
    ].filter(Boolean);
    const domain = data.domain?.expires_at ? domainText(data.domain.name, data.domain.expires_at) : null;
    const seen = placesText(data.places);
    const certificate = service.cert_expires_at ? certificateText(service.cert_expires_at) : null;

    return (
        <div className="space-y-6 animate-fade-in">
            <div>
                {back}
                <div className="flex flex-wrap items-center gap-3 mt-3">
                    <h1 className="text-2xl font-bold text-white break-words">{service.name}</h1>
                    <span className={`status-badge status-${service.status}`}>{slow ? 'slow' : service.status}</span>
                    <span className="inline-flex items-center gap-1.5 text-xs text-slate-400">
                        {service.is_public ? <Eye className="w-3.5 h-3.5" /> : <EyeOff className="w-3.5 h-3.5" />}
                        {service.is_public ? 'On the status page' : 'Private'}
                    </span>
                </div>
                {job && (
                    <p className="text-sm text-slate-400 mt-1">
                        Scheduled job · runs every {spanText(service.job_every ?? 0)}, may be {lateText(service.job_grace ?? 0)} late
                    </p>
                )}
                {!job && <p className="text-sm text-slate-400 mt-1 break-all">
                    <span className="uppercase text-xs">{service.type}</span> {dns && `${service.dns_record} record of `}{service.url}
                    {service.agent && <span className="break-normal"> · checked by {service.agent.built_in ? 'this server' : service.agent.name} {data.places.length > 1 && ` and ${data.places.length - 1} more`} every {service.check_interval} s</span>}
                </p>}
                {expects.length > 0 && <p className="text-sm text-slate-400 mt-1 break-words">The answer: {expects.join(' · ')}</p>}
                {service.source === 'file' && <p className="text-sm text-slate-400 mt-1">Set up in the file, so change it there.</p>}
                {service.version && <p className="text-sm text-slate-400 mt-1 break-all">Runs {service.version}</p>}
                <AlertsGoTo service={service} />
                {domain && (
                    <p
                        className={`flex items-center gap-1.5 text-sm mt-1 ${domain.soon ? 'text-amber-400' : 'text-slate-400'}`}
                        title={new Date(data.domain!.expires_at!).toLocaleString()}
                    >
                        <Globe className="w-3.5 h-3.5 shrink-0" /> {domain.text}
                    </p>
                )}
                {certificate && (
                    <p
                        className={`inline-flex items-center gap-1.5 text-sm mt-1 ${certificate.soon ? 'text-amber-400' : 'text-slate-400'}`}
                        title={new Date(service.cert_expires_at!).toLocaleString()}
                    >
                        <Lock className="w-3.5 h-3.5" /> {certificate.text}
                    </p>
                )}
            </div>

            {/* What is going on */}
            <div className={`glass-card p-5 ${failing ? '!border-red-500/40' : ''}`}>
                <p className="text-lg font-semibold text-white">
                    {failing ? last.reason : slow ? `Slow since ${formatTime(service.slow_since!)}.` : last?.is_up && service.status !== 'unknown' ? texts.up : texts[service.status] ?? texts.unknown}
                </p>
                {failing && <p className="text-sm text-slate-400 mt-1">{texts[service.status]}</p>}
                {slow && <p className="text-sm text-slate-400 mt-1">It answers, so this doesn’t count as downtime.</p>}
                {failing && last.error && (
                    <p className="text-sm font-mono text-slate-300 bg-slate-900/60 rounded-lg px-3 py-2 mt-3 break-all whitespace-pre-wrap max-h-60 overflow-auto">{last.error}</p>
                )}
                {job ? service.last_ping_at && (
                    <p className="text-sm text-slate-400 mt-3">Last report {formatTime(service.last_ping_at)}.</p>
                ) : last ? (
                    <p className="text-sm text-slate-400 mt-3">
                        Last checked {formatTime(last.checked_at)}
                        {last.is_up && `, answered in ${formatMs(last.response_time_ms)}`}
                        {last.is_up && service.type === 'http' && ` with status ${last.status_code}`}.
                        {!failing && lastFailure && ` Last failure: ${lastFailure.reason}, ${formatTime(lastFailure.checked_at)}.`}
                    </p>
                ) : (
                    <p className="text-sm text-slate-400 mt-3">No check has come in yet.</p>
                )}
            </div>

            {/* The places it is checked from */}
            {seen && (
                <section className="glass-card p-5" aria-label="Where it is checked from">
                    <h2 className="text-lg font-semibold text-white">Checked from {data.places.length} places</h2>
                    <p className={`text-sm mt-1 mb-3 ${seen.failing ? 'text-amber-400' : 'text-slate-400'}`}>{seen.text}</p>
                    <ul className="divide-y divide-slate-700/40">
                        {data.places.map((place) => (
                            <li key={place.agent_id} className="py-2.5 flex flex-wrap items-center gap-x-3 gap-y-0.5">
                                <span className={`status-dot-${!place.check ? 'unknown' : place.check.is_up ? 'up' : 'down'} shrink-0`} />
                                <span className="text-sm text-white">{placeName(place)}</span>
                                <span className="text-sm text-slate-400 ml-auto" title={place.check?.error || undefined}>
                                    {!place.check ? 'doesn’t report'
                                        : place.check.is_up ? `answered in ${formatMs(place.check.response_time_ms)}`
                                            : `${place.check.reason}${place.failing_since ? `, since ${formatTime(place.failing_since)}` : ''}`}
                                </span>
                            </li>
                        ))}
                    </ul>
                </section>
            )}

            {/* The address of a job */}
            {data.ping_path && <JobAddress address={window.location.origin + data.ping_path} />}

            {/* Uptime */}
            <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
                {([['24 hours', uptime.day], ['7 days', uptime.week], ['30 days', uptime.month], ['90 days', uptime.quarter]] as const).map(([label, pct]) => (
                    <div key={label} className="glass-card p-4">
                        <p className="text-xs text-slate-400">Uptime, {label}</p>
                        <p className={`font-bold mt-1 ${pct === null ? 'text-slate-500 text-base' : 'text-white text-xl'}`}>{formatUptime(pct)}</p>
                    </div>
                ))}
            </div>

            {/* Response times */}
            {!job && <div className="glass-card p-5">
                <div className="flex flex-wrap items-center justify-between gap-3 mb-4">
                    <h2 className="text-lg font-semibold text-white">Response time</h2>
                    <div className="flex rounded-lg border border-slate-700 overflow-hidden" role="group" aria-label="Time range">
                        {ranges.map((r) => (
                            <button
                                key={r.hours}
                                onClick={() => setHours(r.hours)}
                                aria-pressed={hours === r.hours}
                                className={`px-3 py-1.5 text-xs font-medium transition-colors ${hours === r.hours ? 'bg-brand-600 text-white' : 'text-slate-400 hover:text-white hover:bg-slate-800'}`}
                            >
                                {r.label}
                            </button>
                        ))}
                    </div>
                </div>
                {data.points.length > 0 ? (
                    <ResponseTimeChart points={data.points} hours={data.hours} stepSeconds={data.step_seconds} />
                ) : (
                    <p className="text-sm text-slate-400 py-8 text-center">No checks in this time range.</p>
                )}
            </div>}

            <div className={`grid grid-cols-1 gap-6 ${job ? '' : 'lg:grid-cols-2'}`}>
                {/* Failed checks */}
                {!job && <div className="glass-card p-5">
                    <h2 className="text-lg font-semibold text-white">Failed checks</h2>
                    <p className="text-xs text-slate-400 mb-3">From the last 7 days, newest first</p>
                    {data.failures.length > 0 ? (
                        <ul className="divide-y divide-slate-700/40 max-h-96 overflow-auto">
                            {data.failures.map((f) => (
                                <li key={f.checked_at} className="py-2.5">
                                    <div className="flex items-baseline justify-between gap-3">
                                        <span className="text-sm text-white">{f.reason}</span>
                                        <span className="text-xs text-slate-400 whitespace-nowrap">{formatTime(f.checked_at)}</span>
                                    </div>
                                    {f.error && <p className="text-xs text-slate-400 mt-0.5 break-all">{f.error}</p>}
                                </li>
                            ))}
                        </ul>
                    ) : (
                        <p className="text-sm text-slate-400">No check failed.</p>
                    )}
                </div>}

                {/* Incidents */}
                <div className="glass-card p-5">
                    <h2 className="text-lg font-semibold text-white mb-3">Incidents</h2>
                    {data.incidents.length > 0 ? (
                        <ul className="divide-y divide-slate-700/40">
                            {data.incidents.map((i) => (
                                <li key={i.id} className="py-2.5">
                                    <div className="flex items-start justify-between gap-3">
                                        <span className="text-sm text-white">{i.title}</span>
                                        <span className={`status-badge ${i.status === 'resolved' ? 'status-up' : 'status-degraded'}`}>{i.status}</span>
                                    </div>
                                    <p className="text-xs text-slate-400 mt-0.5">
                                        {i.cause && `${i.cause}. `}
                                        Started {formatTime(i.failing_since ?? i.started_at)}
                                        {i.resolved_at && `, resolved ${formatTime(i.resolved_at)}`}
                                    </p>
                                    {i.changes?.map((c) => (
                                        <p key={c.id} className="text-xs text-amber-300 mt-0.5 break-words">{changeBefore(c, i.started_at)}</p>
                                    ))}
                                    {i.status !== 'resolved' && <div className="mt-2"><TakeIncident incident={i} /></div>}
                                </li>
                            ))}
                        </ul>
                    ) : (
                        <p className="text-sm text-slate-400">No incidents recorded.</p>
                    )}
                </div>
            </div>

            {/* Changes */}
            {data.changes.length > 0 && (
                <div className="glass-card p-5">
                    <h2 className="text-lg font-semibold text-white mb-3">What changed</h2>
                    <ul className="divide-y divide-slate-700/40">
                        {data.changes.map((c) => (
                            <li key={c.id} className="py-2.5 flex flex-wrap items-baseline justify-between gap-x-4 gap-y-0.5">
                                <span className="text-sm text-white break-all">{changeText(c)}</span>
                                <span className="text-xs text-slate-400 whitespace-nowrap">{formatTime(c.happened_at)}</span>
                            </li>
                        ))}
                    </ul>
                </div>
            )}

            {/* Badges */}
            {service.is_public && (
                <div className="glass-card p-5 space-y-3">
                    <h2 className="text-lg font-semibold text-white">Badges for a README</h2>
                    <CopyField label="Status" value={badgeMarkdown(window.location.origin, service.id, 'status', service.name)} />
                    <CopyField label="Uptime" value={badgeMarkdown(window.location.origin, service.id, 'uptime', service.name)} />
                </div>
            )}
        </div>
    );
}

// AlertsGoTo says who hears when the service goes down
function AlertsGoTo({ service }: { service: Service }) {
    const { data: channels } = useQuery<NotificationChannel[]>({ queryKey: ['admin-channels'], queryFn: () => getNotificationChannels().then((r) => r.data) });
    if (!channels) return null;
    const names = channels.filter((c) => c.enabled && hears(c, service)).map((c) => c.name);
    return (
        <p className={`flex items-center gap-1.5 text-sm mt-1 ${names.length > 0 ? 'text-slate-400' : 'text-amber-400'}`}>
            {names.length > 0 ? <Bell className="w-3.5 h-3.5 shrink-0" aria-hidden /> : <BellOff className="w-3.5 h-3.5 shrink-0" aria-hidden />}
            {names.length > 0 ? `Alerts go to ${listText(names)}` : 'No alert channel hears about it'}
        </p>
    );
}

// JobAddress shows what a scheduled job calls when it is done
function JobAddress({ address }: { address: string }) {
    return (
        <section className="glass-card p-5 space-y-3" aria-label="How the job reports">
            <h2 className="text-lg font-semibold text-white">How the job reports</h2>
            <p className="text-sm text-slate-400">
                The job calls this address when it is done. At the end it takes <code>/fail</code> or the job’s exit code, which is what the crontab line does.
                Keep it to yourself: whoever has it can say that the job ran.
            </p>
            <CopyField label="Address" value={address} />
            <CopyField label="Example for a crontab" value={crontabLine(address)} />
            <p className="text-sm text-slate-400">
                <a href="https://github.com/stealthy-developer/UptimeHub/blob/main/docs/scheduled-jobs.md" target="_blank" rel="noreferrer" className="text-brand-400 hover:text-brand-300">
                    Examples for Kubernetes, systemd, Windows and more
                </a>
            </p>
        </section>
    );
}
