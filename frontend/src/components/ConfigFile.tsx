'use client';

import { useQuery } from '@tanstack/react-query';
import { FileText, XCircle } from 'lucide-react';
import { configFileExportUrl, getConfigFile } from '@/lib/api';
import { useCanChange } from '@/lib/useMe';
import type { ConfigFileState } from '@/types';

const guide = 'https://github.com/stealthy-developer/UptimeHub/blob/main/docs/config-file.md';

// What became of the file with services and alerts, or how to start with one
export default function ConfigFile() {
    const canChange = useCanChange();
    const { data: file } = useQuery<ConfigFileState>({
        queryKey: ['config-file'],
        queryFn: () => getConfigFile().then((r) => r.data),
        refetchInterval: 15_000,
    });
    if (!file) return null;

    if (!file.enabled) {
        if (!canChange) return null;
        return (
            <p className="text-sm text-slate-400">
                <FileText className="w-4 h-4 inline mr-1.5 align-text-bottom" aria-hidden />
                Services and alerts can also live in a file in Git:{' '}
                <a href={configFileExportUrl} className="text-brand-400 hover:text-brand-300">download yours as a file</a> or{' '}
                <a href={guide} target="_blank" rel="noreferrer" className="text-brand-400 hover:text-brand-300">read how it works</a>.
            </p>
        );
    }
    return (
        <section aria-label="Setup from a file" className={`glass-card p-4 text-sm space-y-2 ${file.problems.length > 0 ? '!border-red-500/40' : ''}`}>
            {file.problems.length > 0 ? (
                <>
                    <p className="text-red-400 flex gap-2">
                        <XCircle className="w-4 h-4 mt-0.5 shrink-0" aria-hidden />
                        {file.file} has mistakes, so it changes nothing{file.applied_at && ' and the last good version stays in use'}:
                    </p>
                    {file.problems.map((p) => (
                        <pre key={p} className="font-mono text-xs text-slate-300 bg-slate-900/60 rounded-lg px-3 py-2 whitespace-pre-wrap break-words">{p}</pre>
                    ))}
                </>
            ) : (
                <p className="text-slate-300 flex gap-2">
                    <FileText className="w-4 h-4 mt-0.5 shrink-0 text-slate-400" aria-hidden />
                    <span>
                        {file.services} services and {file.alerts} alert channels come from {file.file}.
                        {file.applied_at ? ` Last change ${new Date(file.applied_at).toLocaleString()}.` : ' It is being read.'}
                    </span>
                </p>
            )}
            {file.warnings.map((w) => <p key={w} className="text-amber-400">{w}</p>)}
        </section>
    );
}
