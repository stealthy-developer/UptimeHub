'use client';

import { useEffect, useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { CheckCircle2 } from 'lucide-react';
import Logo from '@/components/Logo';
import { apiErrorMessage, confirmSubscription, subscribe, unsubscribe } from '@/lib/api';
import { siteName } from '@/lib/site';
import { useSite } from '@/lib/useSite';

// Where visitors ask for news by email. The links in the emails lead here too,
// with ?confirm= or ?leave=. They only show a button, because some mail
// programs open every link to look for viruses.
export default function SubscribePage() {
    const site = useSite('News by email');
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

    let content = null;
    if (ask.isSuccess) {
        content = <Done title="Please check your inbox">Open the link that we sent you, and you will get news about {name}. If nothing arrives, look in the spam folder.</Done>;
    } else if (confirm.isSuccess) {
        content = <Done title="You will get news by email">We write when there is an incident or planned maintenance. Every email has a link to stop them.</Done>;
    } else if (leave.isSuccess) {
        content = <Done title="You won’t get any more emails">Your address is deleted.</Done>;
    } else if (link?.what === 'confirm') {
        content = (
            <>
                <h1 className="text-xl font-bold text-white">Get news about {name}?</h1>
                <button onClick={() => confirm.mutate(link.token)} disabled={confirm.isPending} className="btn-primary w-full">Yes, send me news by email</button>
            </>
        );
    } else if (link?.what === 'leave') {
        content = (
            <>
                <h1 className="text-xl font-bold text-white">Stop the emails about {name}?</h1>
                <button onClick={() => leave.mutate(link.token)} disabled={leave.isPending} className="btn-primary w-full">Yes, stop them</button>
            </>
        );
    } else if (site && !site.emails) {
        content = <p className="text-slate-300">This status page doesn’t send emails.</p>;
    } else {
        content = (
            <form
                onSubmit={(e) => { e.preventDefault(); ask.mutate(String(new FormData(e.currentTarget).get('email') ?? '')); }}
                className="space-y-4"
            >
                <h1 className="text-xl font-bold text-white">Get news about {name} by email</h1>
                <p className="text-sm text-slate-400">We write when there is an incident or planned maintenance, and use your address for nothing else.</p>
                <label className="block text-sm font-medium text-slate-300">
                    Email address
                    <input name="email" type="email" autoComplete="email" maxLength={254} className="input-field mt-1" placeholder="you@example.com" required />
                </label>
                <button type="submit" disabled={ask.isPending} className="btn-primary w-full">{ask.isPending ? 'Please wait...' : 'Send me the link to confirm'}</button>
            </form>
        );
    }

    return (
        <div className="min-h-screen flex items-center justify-center px-6">
            <main className="w-full max-w-md animate-fade-in space-y-6">
                <div className="flex justify-center"><Logo site={site} size="large" /></div>
                <div className="glass-card p-8 space-y-5">
                    {ready && content}
                    {error && <p role="alert" className="text-sm text-red-400">{apiErrorMessage(error, 'That didn’t work. Please try again later.')}</p>}
                </div>
                <p className="text-center text-sm"><a href="/" className="text-slate-400 hover:text-white">Back to the status page</a></p>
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
