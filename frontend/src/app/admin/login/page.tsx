'use client';

import { useEffect, useState } from 'react';
import { useRouter } from 'next/navigation';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import Logo from '@/components/Logo';
import { login, apiErrorMessage, getSignInOptions, ssoStartUrl } from '@/lib/api';
import { nextPage } from '@/lib/session';
import { siteName, ssoProblem } from '@/lib/site';
import { useSite } from '@/lib/useSite';
import type { SignInOptions } from '@/types';
import { Building2, Lock } from 'lucide-react';

export default function LoginPage() {
    const router = useRouter();
    const queryClient = useQueryClient();
    const [email, setEmail] = useState('');
    const [password, setPassword] = useState('');
    const [error, setError] = useState('');
    const [loading, setLoading] = useState(false);
    const site = useSite('Sign in');
    const { data: options } = useQuery<SignInOptions>({
        queryKey: ['sign-in-options'],
        queryFn: () => getSignInOptions().then((r) => r.data),
    });

    // Where to go afterwards, and what went wrong with the company login
    const [next, setNext] = useState('/admin');
    useEffect(() => {
        setNext(nextPage(window.location.search));
        const code = new URLSearchParams(window.location.search).get('sso');
        if (!code) return;
        setError(ssoProblem(code));
        window.history.replaceState(null, '', window.location.pathname);
    }, []);

    const handleSubmit = async (e: React.FormEvent) => {
        e.preventDefault();
        setError('');
        setLoading(true);

        try {
            await login(email, password);
            queryClient.clear(); // somebody else may have been signed in here
            router.push(next);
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
                        <a href={ssoStartUrl(next)} className="btn-primary w-full flex items-center justify-center gap-2">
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
                            <label htmlFor="email" className="block text-sm font-medium text-slate-300 mb-2">
                                Email
                            </label>
                            <input
                                id="email"
                                name="email"
                                type="email"
                                autoComplete="username"
                                value={email}
                                onChange={(e) => setEmail(e.target.value)}
                                className="input-field"
                                placeholder="admin@uptimehub.local"
                                required
                            />
                        </div>

                        <div>
                            <label htmlFor="password" className="block text-sm font-medium text-slate-300 mb-2">
                                Password
                            </label>
                            <input
                                id="password"
                                name="password"
                                type="password"
                                autoComplete="current-password"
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
