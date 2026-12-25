import { useQuery } from '@tanstack/react-query';
import { useEffect } from 'react';
import { getSite } from '@/lib/api';
import { siteName, type Site } from '@/lib/site';

// useSiteData loads how the status page looks
export const useSiteData = () => useQuery<Site>({ queryKey: ['site'], queryFn: () => getSite().then((r) => r.data) }).data;

// useSite does that too, and names the browser tab
export function useSite(tab: string) {
    const data = useSiteData();
    useEffect(() => {
        if (data) document.title = `${siteName(data)} — ${tab}`;
    }, [data, tab]);
    return data;
}
