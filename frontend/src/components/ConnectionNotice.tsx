'use client';

import { useQuery } from '@tanstack/react-query';
import { WifiOff } from 'lucide-react';
import { getAdminAgents } from '@/lib/api';
import type { Agent } from '@/types';

/** Says on every admin page when the server itself has no internet. */
export default function ConnectionNotice() {
    const { data: agents } = useQuery<Agent[]>({
        queryKey: ['admin-agents'],
        queryFn: () => getAdminAgents().then((r) => r.data),
        refetchInterval: 30_000,
    });
    const since = agents?.find((a) => a.built_in && a.status === 'active')?.metadata?.internet_lost_since;
    if (typeof since !== 'string') return null;
    return (
        <div role="status" className="mb-6 flex items-start gap-3 rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-3 text-sm text-amber-300">
            <WifiOff className="w-5 h-5 shrink-0" />
            <p>
                This server has had no internet connection since {new Date(since).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}.
                Services on the internet are shown as unknown until it is back.
            </p>
        </div>
    );
}
