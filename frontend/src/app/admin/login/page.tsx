'use client';

import { useEffect, useRef, useState } from 'react';
import { useRouter } from 'next/navigation';
import { useQuery } from '@tanstack/react-query';
import Logo from '@/components/Logo';
import { login, apiErrorMessage, finishSSO, getSignInOptions, ssoStartUrl } from '@/lib/api';
import { siteName, ssoProblem } from '@/lib/site';
import { useSite } from '@/lib/useSite';
import type { LoginResponse, SignInOptions } from '@/types';
import { Building2, Lock } from 'lucide-react';

export default function LoginPage() {
    const router = useRouter();
    const [email, setEmail] = useState('');
    const [password, setPassword] = useState('');
    const [error, setError] = useState('');
    const [loading, setLoading] = useState(false);
    const site = useSite('Sign in');
    const { data: options } = useQuery<SignInOptions>({
        queryKey: ['sign-in-options'],
        queryFn: () => getSignInOptions().then((r) => r.data),
    });

    const enter = (session: LoginResponse) => {
        localStorage.setItem('uptimehub_token', session.token);
        localStorage.setItem('uptimehub_user', JSON.stringify({ name: session.name, email: session.email, role: session.role }));
        router.push('/admin');
    };

    // Back from the company login: pick up the session, or say what went wrong
    const returned = useRef(false);
    useEffect(() => {
        const code = new URLSearchParams(window.location.search).get('sso');
        if (!code || returned.current) return;
        returned.current = true; // the session can be fetched once
        window.history.replaceState(null, '', window.location.pathname);
        if (code !== 'done') {
            setError(ssoProblem(code));
            return;
        }
        setLoading(true);
        finishSSO().then((r) => enter(r.data))
            .catch((err) => setError(apiErrorMessage(err, ssoProblem(''))))
            .finally(() => setLoading(false));
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    const handleSubmit = async (e: React.FormEvent) => {
        e.preventDefault();
        setError('');
        setLoading(true);

        try {
            enter((await login(email, password)).data);
        } catch (err) {
            const status = (err as { response?: { status?: number } })?.response?.status;
            setError(
                status === 401
                    ? 'Invalid email or password'
                    : apiErrorMessage(err, "Couldn't sign in: the UptimeHub server didn't answer as expected. Check that it is running.")
            );
        } finally {
            setLoading(false);
        }
    };

    return (
        <div className="min-h-screen flex items-center justify-center px-6">
            <div className="w-full max-w-md animate-fade-in">
                {/* Logo */}
                <div className="text-center mb-8">
                    <div className="flex justify-center mb-4"><Logo site={site} size="large" /></div>
                    <h1 className="text-2xl font-bold text-white">{siteName(site)} Admin</h1>
                    <p className="text-slate-400 mt-1">Sign in to manage your monitoring</p>
                </div>

                {/* Login Form */}
                <div className="glass-card p-8 space-y-5">
                    {error && (
                        <div role="alert" className="bg-red-500/10 border border-red-500/30 text-red-400 text-sm rounded-xl px-4 py-3">
                            {error}
                        </div>
                    )}
                    {options?.sso && (
                        <a href={ssoStartUrl} className="btn-primary w-full flex items-center justify-center gap-2">
                            <Building2 className="w-4 h-4" />
                            Sign in with {options.sso}
                        </a>
                    )}
                    {options?.sso && options.password && (
                        <p className="text-center text-xs text-slate-500">or with a password</p>
                    )}
                    {/* Also while the options load, and when they don't */}
                    {options?.password !== false && <form onSubmit={handleSubmit} className="space-y-5">

                        <div>
                            <label className="block text-sm font-medium text-slate-300 mb-2">
                                Email
                            </label>
                            <input
                                type="email"
                                value={email}
                                onChange={(e) => setEmail(e.target.value)}
                                className="input-field"
                                placeholder="admin@uptimehub.local"
                                required
                            />
                        </div>

                        <div>
                            <label className="block text-sm font-medium text-slate-300 mb-2">
                                Password
                            </label>
                            <input
                                type="password"
                                value={password}
                                onChange={(e) => setPassword(e.target.value)}
                                className="input-field"
                                placeholder="••••••••"
                                required
                            />
                        </div>

                        <button
                            type="submit"
                            disabled={loading}
                            className="btn-primary w-full flex items-center justify-center gap-2"
                        >
                            {loading ? (
                                <div className="w-5 h-5 border-2 border-white border-t-transparent rounded-full animate-spin" />
                            ) : (
                                <>
                                    <Lock className="w-4 h-4" />
                                    Sign In
                                </>
                            )}
                        </button>
                    </form>}
                </div>

                <p className="text-center text-sm text-slate-500 mt-6">
                    <a href="/" className="text-brand-400 hover:text-brand-300 transition-colors">
                        ← Back to status page
                    </a>
                </p>
            </div>
        </div>
    );
}
