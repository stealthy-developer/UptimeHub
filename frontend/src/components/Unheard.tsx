'use client';

import Link from 'next/link';
import { useQuery } from '@tanstack/react-query';
import { BellOff } from 'lucide-react';
import { getAdminServices, getNotificationChannels } from '@/lib/api';
import { unheardText } from '@/lib/scope';
import type { NotificationChannel, Service } from '@/types';

/** Says so when an outage would reach nobody. Without that, people would find out during one. */
export default function Unheard({ link = true }: { link?: boolean }) {
    const { data: services } = useQuery<Service[]>({ queryKey: ['admin-services'], queryFn: () => getAdminServices().then((r) => r.data) });
    const { data: channels } = useQuery<NotificationChannel[]>({ queryKey: ['admin-channels'], queryFn: () => getNotificationChannels().then((r) => r.data) });
    const text = services && channels && unheardText(services, channels);
    if (!text) return null;
    return (
        <p role="status" className="bg-amber-500/10 border border-amber-500/30 text-amber-300 text-sm rounded-xl px-4 py-3 flex gap-2">
            <BellOff className="w-4 h-4 mt-0.5 shrink-0" aria-hidden />
            <span>
                {text}{link && <>{' '}<Link href="/admin/settings/alerts" className="underline underline-offset-2 hover:text-white">Alert channels</Link></>}
            </span>
        </p>
    );
}
