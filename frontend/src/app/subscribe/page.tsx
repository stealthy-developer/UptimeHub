'use client';

import { useEffect, useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { CheckCircle2 } from 'lucide-react';
import LanguageChoice from '@/components/LanguageChoice';
import Logo from '@/components/Logo';
import { apiErrorMessage, confirmSubscription, subscribe, unsubscribe } from '@/lib/api';
import { fill } from '@/lib/languages';
import { siteName } from '@/lib/site';
import { usePublicPage } from '@/lib/usePublicPage';

// Where visitors ask for news by email. The links in the emails lead here too,
// with ?confirm= or ?leave=. They only show a button, because some mail
// programs open every link to look for viruses.
export default function SubscribePage() {
    const { site, t, language, choose } = usePublicPage('news');
    const [link, setLink] = useState<{ what: 'confirm' | 'leave'; token: string } | null>(null);
    const [ready, setReady] = useState(false);
    useEffect(() => {
        const query = new URLSearchParams(window.location.search);
        for (const what of ['confirm', 'leave'] as const) {
            const token = query.get(what);
            if (token) setLink({ what, token });
        }
        setReady(true);
    }, []);

    const ask = useMutation({ mutationFn: subscribe });
    const confirm = useMutation({ mutationFn: confirmSubscription });
    const leave = useMutation({ mutationFn: unsubscribe });
    const error = ask.error ?? confirm.error ?? leave.error;
    const name = siteName(site);
    // The server only speaks English
    const problem = error && apiErrorMessage(error, '');

    let content = null;
    if (ask.isSuccess) {
        content = <Done title={t.checkInbox}>{fill(t.checkInboxText, { name })}</Done>;
    } else if (confirm.isSuccess) {
        content = <Done title={t.confirmed}>{t.confirmedText}</Done>;
    } else if (leave.isSuccess) {
        content = <Done title={t.left}>{t.leftText}</Done>;
    } else if (link?.what === 'confirm') {
        content = (
            <>
                <h1 className="text-xl font-bold text-white">{fill(t.confirm, { name })}</h1>
                <button onClick={() => confirm.mutate(link.token)} disabled={confirm.isPending} className="btn-primary w-full">{t.confirmButton}</button>
            </>
        );
    } else if (link?.what === 'leave') {
        content = (
            <>
                <h1 className="text-xl font-bold text-white">{fill(t.leave, { name })}</h1>
                <button onClick={() => leave.mutate(link.token)} disabled={leave.isPending} className="btn-primary w-full">{t.leaveButton}</button>
            </>
        );
    } else if (site && !site.emails) {
        content = <p className="text-slate-300">{t.noEmails}</p>;
    } else {
        content = (
            <form
                onSubmit={(e) => { e.preventDefault(); ask.mutate({ email: String(new FormData(e.currentTarget).get('email') ?? ''), language }); }}
                className="space-y-4"
            >
                <h1 className="text-xl font-bold text-white">{fill(t.newsAbout, { name })}</h1>
                <p className="text-sm text-slate-400">{t.newsText}</p>
                <label className="block text-sm font-medium text-slate-300">
                    {t.address}
                    <input name="email" type="email" autoComplete="email" maxLength={254} className="input-field mt-1" placeholder="you@example.com" required />
                </label>
                <button type="submit" disabled={ask.isPending} className="btn-primary w-full">{ask.isPending ? t.wait : t.sendLink}</button>
            </form>
        );
    }

    return (
        <div className="min-h-screen flex items-center justify-center px-6">
            <main className="w-full max-w-md animate-fade-in space-y-6">
                <div className="flex justify-center"><Logo site={site} size="large" /></div>
                <div className="glass-card p-8 space-y-5">
                    {ready && content}
                    {error && <p role="alert" className="text-sm text-red-400">{language === 'en' ? problem || t.failed : `${t.failed}${problem ? ` (${problem})` : ''}`}</p>}
                </div>
                <p className="text-center text-sm"><a href="/" className="text-slate-400 hover:text-white">{t.back}</a></p>
                <div className="text-center"><LanguageChoice language={language} label={t.language} choose={choose} /></div>
            </main>
        </div>
    );
}

function Done({ title, children }: { title: string; children: React.ReactNode }) {
    return (
        <div role="status" className="text-center space-y-2">
            <CheckCircle2 className="w-10 h-10 text-emerald-400 mx-auto" aria-hidden />
            <h1 className="text-xl font-bold text-white">{title}</h1>
            <p className="text-sm text-slate-400">{children}</p>
        </div>
    );
}
