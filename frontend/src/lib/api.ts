import axios from 'axios';
import { loginUrl } from './session';

// The master serves these pages, so /api is on the same address. Set
// NEXT_PUBLIC_API_URL at build time only to host the pages somewhere else.
const API_URL = process.env.NEXT_PUBLIC_API_URL || '';

// Pages on another address need to say that cookies go along
const withCredentials = API_URL !== '';

// The session is in a cookie that scripts can't read. The server only takes
// changes that come with this header, which no other site can send along.
const pageHeaders = { 'Content-Type': 'application/json', 'X-UptimeHub-Page': '1' };

// ─── Public API (no auth) ───────────────────────────────────────────

export const publicApi = axios.create({
    baseURL: API_URL,
    headers: { 'Content-Type': 'application/json' },
});

// ─── Admin API ──────────────────────────────────────────────────────

// For signing in and out, where a 401 is an answer
const sessionApi = axios.create({ baseURL: API_URL, headers: pageHeaders, withCredentials });

export const adminApi = axios.create({ baseURL: API_URL, headers: pageHeaders, withCredentials });

// The session has ended: sign in again and come back to the same page
let leaving = false;
adminApi.interceptors.response.use(
    (response) => response,
    (error) => {
        if (error.response?.status === 401 && typeof window !== 'undefined' && !leaving) {
            leaving = true; // every request on the page gets a 401
            window.location.assign(loginUrl(window.location.pathname, window.location.search));
        }
        return Promise.reject(error);
    }
);

// ─── API Functions ──────────────────────────────────────────────────

// Public
export const getStatus = () => publicApi.get('/api/status');
export const getServiceHistory = (id: string) => publicApi.get(`/api/status/${id}/history`);
export const getPublicIncidents = () => publicApi.get('/api/incidents');
export const getMaintenance = () => publicApi.get('/api/maintenance');

export const getSite = () => publicApi.get('/api/site');

// News by email. The header says that a page of ours asks.
// language is the one of the page, which the emails will be in too
export const subscribe = (person: { email: string; language: string }) => sessionApi.post('/api/subscribers', person);
export const confirmSubscription = (token: string) => sessionApi.post('/api/subscribers/confirm', { token });
export const unsubscribe = (token: string) => sessionApi.post('/api/subscribers/unsubscribe', { token });

// Auth
export const login = (email: string, password: string) =>
    sessionApi.post('/api/admin/login', { email, password, cookie: true });
export const logout = () => sessionApi.post('/api/admin/logout');

export const getSignInOptions = () => publicApi.get('/api/admin/sso');
export const ssoStartUrl = (next: string) => `${API_URL}/api/admin/sso/start?next=${encodeURIComponent(next)}`;

// Admin — API keys
export const getApiKeys = () => adminApi.get('/api/admin/api-keys');
export const createApiKey = (data: Record<string, unknown>) => adminApi.post('/api/admin/api-keys', data);
export const deleteApiKey = (id: string) => adminApi.delete(`/api/admin/api-keys/${id}`);

// Admin — How the status page looks
export const updateSite = (data: Record<string, unknown>) => adminApi.put('/api/admin/site', data);
export const uploadLogo = (logo: File) =>
    adminApi.put('/api/admin/site/logo', logo, { headers: { 'Content-Type': logo.type || 'application/octet-stream' } });
export const deleteLogo = () => adminApi.delete('/api/admin/site/logo');
export const getStatusCopy = () => adminApi.get('/api/admin/status-copy');
export const copyStatusNow = () => adminApi.post('/api/admin/status-copy');

// Admin — Visitors who get news by email
export const getSubscribers = () => adminApi.get('/api/admin/subscribers');
export const deleteSubscriber = (id: string) => adminApi.delete(`/api/admin/subscribers/${id}`);
export const sendTestMail = () => adminApi.post('/api/admin/subscribers/test');

// Admin — Setup from a file
export const getConfigFile = () => adminApi.get('/api/admin/config-file');
export const configFileExportUrl = `${API_URL}/api/admin/config-file/export`;

// Admin — Services
export const getAdminServices = () => adminApi.get('/api/admin/services');
export const getAdminService = (id: string, hours: number) =>
    adminApi.get(`/api/admin/services/${id}`, { params: { hours } });
export const createService = (data: Record<string, unknown>) =>
    adminApi.post('/api/admin/services', data);
export const updateService = (id: string, data: Record<string, unknown>) =>
    adminApi.put(`/api/admin/services/${id}`, data);
export const deleteService = (id: string) =>
    adminApi.delete(`/api/admin/services/${id}`);

// Changes or deletes several at once: { ids, delete } or { ids, group_name, ... }
export const changeServices = (data: Record<string, unknown>) =>
    adminApi.post('/api/admin/services/bulk', data);

// Admin — Docker containers that nobody is watching
export const getContainers = () => adminApi.get('/api/admin/containers');

// Admin — Agents & Groups
export const getAdminAgents = () => adminApi.get('/api/admin/agents');
export const deleteAgent = (id: string) => adminApi.delete(`/api/admin/agents/${id}`);
export const getAgentGroups = () => adminApi.get('/api/admin/agent-groups');
export const createAgentGroup = (name: string) => adminApi.post('/api/admin/agent-groups', { name });
export const deleteAgentGroup = (id: string) => adminApi.delete(`/api/admin/agent-groups/${id}`);

// Admin — Incidents
// The newest ones, or the ones before a time. INCIDENTS_SHOWN is how many the
// server sends at once; open ones come on top of that.
export const INCIDENTS_SHOWN = 200;
export const getAdminIncidents = (before?: string) => adminApi.get('/api/admin/incidents', { params: { before } });
export const createIncident = (data: Record<string, unknown>) =>
    adminApi.post('/api/admin/incidents', data);
export const updateIncident = (id: string, data: Record<string, unknown>) =>
    adminApi.put(`/api/admin/incidents/${id}`, data);
// Says that whoever is signed in looks after an open incident, or doesn't any more
export const takeIncident = (id: string) => adminApi.post(`/api/admin/incidents/${id}/taken`);
export const releaseIncident = (id: string) => adminApi.delete(`/api/admin/incidents/${id}/taken`);
export const deleteIncident = (id: string) => adminApi.delete(`/api/admin/incidents/${id}`);

// Admin — Maintenance
export const getAdminMaintenance = () => adminApi.get('/api/admin/maintenance');
export const createMaintenance = (data: Record<string, unknown>) =>
    adminApi.post('/api/admin/maintenance', data);
export const updateMaintenance = (id: string, data: Record<string, unknown>) =>
    adminApi.put(`/api/admin/maintenance/${id}`, data);
export const deleteMaintenance = (id: string) =>
    adminApi.delete(`/api/admin/maintenance/${id}`);

// Admin — Alerts
export const getNotificationChannels = () => adminApi.get('/api/admin/alerts/channels');
export const createNotificationChannel = (data: Record<string, unknown>) =>
    adminApi.post('/api/admin/alerts/channels', data);
export const updateNotificationChannel = (id: string, data: Record<string, unknown>) =>
    adminApi.put(`/api/admin/alerts/channels/${id}`, data);
export const deleteNotificationChannel = (id: string) =>
    adminApi.delete(`/api/admin/alerts/channels/${id}`);
export const testNotificationChannel = (id: string) =>
    adminApi.post(`/api/admin/alerts/channels/${id}/test`);
export const getAlertLog = () => adminApi.get('/api/admin/alerts/log');
export const runFireDrill = (serviceId: string) =>
    adminApi.post('/api/admin/alerts/drill', { service_id: serviceId });

// Admin — Users and own account
export const getMe = () => adminApi.get('/api/admin/me');
export const changeMyPassword = (currentPassword: string, newPassword: string) =>
    adminApi.put('/api/admin/me/password', { current_password: currentPassword, new_password: newPassword });
export const signOutOthers = () => adminApi.post('/api/admin/me/sign-out-others');
export const getUsers = () => adminApi.get('/api/admin/users');
export const createUser = (data: Record<string, unknown>) => adminApi.post('/api/admin/users', data);
export const updateUser = (id: string, data: Record<string, unknown>) =>
    adminApi.put(`/api/admin/users/${id}`, data);
export const deleteUser = (id: string) => adminApi.delete(`/api/admin/users/${id}`);

// apiErrorMessage turns an API error into a sentence for the UI.
export function apiErrorMessage(err: unknown, fallback = 'Something went wrong'): string {
    const data = (err as { response?: { data?: { error?: string; message?: string } } })?.response?.data;
    if (!data?.error) return fallback;
    return data.message ? `${data.error}. ${data.message}` : data.error;
}
