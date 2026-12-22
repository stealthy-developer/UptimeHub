import { Activity } from 'lucide-react';
import { siteName, textOn, type Site } from '@/lib/site';

// The logo set in the admin UI, or UptimeHub's own in the chosen color
export default function Logo({ site, size = 'small' }: { site?: Site; size?: 'small' | 'large' }) {
    const large = size === 'large';
    if (site?.logo_url) {
        const url = (process.env.NEXT_PUBLIC_API_URL || '') + site.logo_url;
        // eslint-disable-next-line @next/next/no-img-element
        return <img src={url} alt={siteName(site)} className={large ? 'h-16 max-w-[240px] object-contain' : 'h-10 max-w-[160px] object-contain'} />;
    }
    const style = site?.color ? { background: site.color, color: textOn(site.color) } : undefined;
    return (
        <div
            style={style}
            className={`${large ? 'w-16 h-16 rounded-2xl' : 'w-10 h-10 rounded-xl'} shrink-0 text-white bg-gradient-to-br from-brand-500 to-brand-700 flex items-center justify-center`}
        >
            <Activity className={large ? 'w-8 h-8' : 'w-5 h-5'} />
        </div>
    );
}
