const { PHASE_DEVELOPMENT_SERVER } = require('next/constants');

/** @returns {import('next').NextConfig} */
module.exports = (phase) => {
    // `npm run dev`: the API is a master running on its own, see `make master-run`
    if (phase === PHASE_DEVELOPMENT_SERVER) {
        const master = (process.env.API_URL || 'http://localhost:8080').replace(/\/+$/, '');
        return {
            rewrites: async () => [{ source: '/api/:path*', destination: `${master}/api/:path*` }],
        };
    }
    // The built pages are plain files in out/. The master serves them itself
    // (master/internal/web), so nothing here may need a Node.js server.
    return { output: 'export' };
};
