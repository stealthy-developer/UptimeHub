import { useQuery } from '@tanstack/react-query';
import { useEffect } from 'react';
import { getSite } from '@/lib/api';
import { siteName, type Site } from '@/lib/site';

// useSite loads how the status page looks, and names the browser tab
export function useSite(tab: string) {
    const { data } = useQuery<Site>({ queryKey: ['site'], queryFn: () => getSite().then((r) => r.data) });
    useEffect(() => {
        if (data) document.title = `${siteName(data)} — ${tab}`;
    }, [data, tab]);
    return data;
}
