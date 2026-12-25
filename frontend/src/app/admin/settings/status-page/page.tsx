'use client';

import { useEffect, useRef, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { ExternalLink, Palette } from 'lucide-react';
import CopyField from '@/components/CopyField';
import Logo from '@/components/Logo';
import StatusCopy from '@/components/StatusCopy';
import Subscribers from '@/components/Subscribers';
import { apiErrorMessage, deleteLogo, updateSite, uploadLogo } from '@/lib/api';
import { languages } from '@/lib/languages';
import { badgeMarkdown, siteName, type Site } from '@/lib/site';
import { useSite } from '@/lib/useSite';

const ownColor = '#6366f1';

export default function StatusPageSettings() {
    const queryClient = useQueryClient();
    const site = useSite('Admin');
    const [color, setColor] = useState('');
    const [origin, setOrigin] = useState('');
    const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null);
    const file = useRef<HTMLInputElement>(null);

    useEffect(() => setOrigin(window.location.origin), []);
    useEffect(() => setColor(site?.color ?? ''), [site?.color]);

    const handlers = {
        onSuccess: (res: { data: Site }) => {
            queryClient.setQueryData(['site'], res.data);
            setMessage({ ok: true, text: 'Saved. The status page shows it from now on.' });
        },
        onError: (err: unknown) => setMessage({ ok: false, text: apiErrorMessage(err) }),
        onSettled: () => { if (file.current) file.current.value = ''; },
    };
    const save = useMutation({ mutationFn: updateSite, ...handlers });
    const setLogo = useMutation({ mutationFn: (logo: File) => uploadLogo(logo), ...handlers });
    const removeLogo = useMutation({ mutationFn: () => deleteLogo(), ...handlers });

    const handleSubmit = (e: React.FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        save.mutate({ title: f.get('title'), description: f.get('description'), homepage: f.get('homepage'), color, response_times: f.get('response_times') === 'on', language: f.get('language') });
    };

    return (
        <div className="space-y-6 animate-fade-in max-w-3xl">
            <div className="flex flex-wrap items-center justify-between gap-4">
                <div>
                    <h1 className="text-2xl font-bold text-white flex items-center gap-3">
                        <Palette className="w-7 h-7 text-brand-400" />
                        Status page
                    </h1>
                    <p className="text-slate-400 mt-1">Make it look like yours.</p>
                </div>
                <a href="/" target="_blank" rel="noreferrer" className="text-sm text-brand-400 hover:text-brand-300 flex items-center gap-1.5">
                    Open the status page <ExternalLink className="w-4 h-4" />
                </a>
            </div>

            {message && (
                <div role="status" className={`text-sm rounded-xl px-4 py-3 border ${message.ok
                    ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-400'
                    : 'bg-red-500/10 border-red-500/30 text-red-400'}`}>
                    {message.text}
                </div>
            )}

            <div className="glass-card p-6 space-y-6">
                <div className="flex flex-wrap items-center gap-4">
                    <Logo site={site && { ...site, color }} />
                    <div className="space-y-1">
                        <div className="flex flex-wrap items-center gap-3">
                            <label className="btn-primary cursor-pointer text-sm focus-within:ring-2 focus-within:ring-white">
                                {site?.logo_url ? 'Change the logo' : 'Upload a logo'}
                                <input
                                    ref={file}
                                    type="file"
                                    accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml"
                                    className="sr-only"
                                    onChange={(e) => { const logo = e.target.files?.[0]; if (logo) setLogo.mutate(logo); }}
                                />
                            </label>
                            {site?.logo_url && (
                                <button type="button" onClick={() => removeLogo.mutate()} className="text-sm text-slate-400 hover:text-red-400">Remove it</button>
                            )}
                        </div>
                        <p className="text-xs text-slate-400">PNG, JPEG, WebP, GIF or SVG, up to 256 KB. The page is dark, so a light logo works best.</p>
                    </div>
                </div>

                {/* Loaded first: the fields only take their first value */}
                {site?.in_file && (
                    <p className="text-sm text-slate-400">The name, text, website, color, language and response times come from the file, so change them there. The logo stays here.</p>
                )}
                {site && !site.in_file && (
                    <form onSubmit={handleSubmit} className="space-y-4">
                        <label className="block text-sm font-medium text-slate-300">
                            Name
                            <input name="title" className="input-field mt-1" placeholder="UptimeHub" maxLength={80} defaultValue={site.title} />
                        </label>
                        <label className="block text-sm font-medium text-slate-300">
                            One or two sentences under the name
                            <textarea name="description" className="input-field mt-1" rows={2} maxLength={300} defaultValue={site.description} />
                        </label>
                        <label className="block text-sm font-medium text-slate-300">
                            Your website, which the logo links to
                            <input name="homepage" type="url" className="input-field mt-1" placeholder="https://example.com" defaultValue={site.homepage} />
                        </label>
                        <div className="flex flex-wrap items-center gap-3">
                            <label className="text-sm font-medium text-slate-300 flex items-center gap-3">
                                Color
                                <input type="color" value={color || ownColor} onChange={(e) => setColor(e.target.value)} className="h-10 w-16 rounded-lg bg-transparent cursor-pointer" />
                            </label>
                            {color && <button type="button" onClick={() => setColor('')} className="text-sm text-slate-400 hover:text-white">Use UptimeHub’s own</button>}
                        </div>
                        <label className="block text-sm font-medium text-slate-300">
                            Language of the page
                            <select name="language" className="input-field mt-1" defaultValue={site.language}>
                                <option value="">Each visitor’s own</option>
                                {Object.entries(languages).map(([code, name]) => <option key={code} value={code}>{name}</option>)}
                            </select>
                            <span className="block text-xs font-normal text-slate-400 mt-1">Names and what you write stay as they are.</span>
                        </label>
                        <label className="flex items-center gap-3 text-sm text-slate-300">
                            <input name="response_times" type="checkbox" defaultChecked={site.response_times} className="w-4 h-4 rounded border-slate-600 text-brand-500 focus:ring-brand-500" />
                            Show how fast the services answer
                        </label>
                        <button type="submit" className="btn-primary" disabled={save.isPending}>{save.isPending ? 'Saving...' : 'Save'}</button>
                    </form>
                )}
            </div>

            <Subscribers />

            <StatusCopy />

            <div className="glass-card p-6 space-y-4">
                <h2 className="text-lg font-semibold text-white">Share it</h2>
                <p className="text-sm text-slate-400">
                    People can follow the feed in a feed reader, or in a chat app that reads feeds. The badge fits in a README; each public service has its own on its page.
                </p>
                {origin && (
                    <>
                        <CopyField label="Feed" value={`${origin}/feed.atom`} />
                        <CopyField label="Badge for all services" value={badgeMarkdown(origin, 'all', 'status', siteName(site))} />
                    </>
                )}
            </div>
        </div>
    );
}
