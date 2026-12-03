import { Link, useLocation } from 'react-router-dom';
import { motion } from 'framer-motion';
import { ArrowLeft, Compass, Home } from 'lucide-react';
import { useDashboardPath } from '../../hooks/useDashboardPath';

const NotFoundPage = () => {
  const location = useLocation();
  const dashboardPath = useDashboardPath();

  return (
    <div className="relative min-h-[82vh] flex items-center justify-center px-4 py-12 overflow-hidden">
      {/* Subtle ambient glow */}
      <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
        <div className="h-80 w-80 rounded-full bg-blue-500/10 dark:bg-blue-500/15 blur-3xl" />
      </div>

      <motion.div
        initial={{ opacity: 0, y: 16 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.4, ease: [0.16, 1, 0.3, 1] }}
        className="relative w-full max-w-xl rounded-3xl border border-slate-200/90 dark:border-slate-800 bg-white/90 dark:bg-[#0f172a]/85 backdrop-blur-xl p-8 sm:p-12 text-center shadow-2xl"
      >
        <div className="inline-flex items-center gap-2 px-3 py-1 rounded-full bg-blue-500/10 border border-blue-500/20 text-blue-600 dark:text-blue-400 text-xs font-semibold mb-6">
          <Compass className="w-3.5 h-3.5" />
          <span>Error 404 · Page Not Found</span>
        </div>

        <h1 className="text-7xl sm:text-8xl font-black tracking-tighter bg-gradient-to-br from-slate-900 via-blue-600 to-indigo-500 dark:from-white dark:via-blue-400 dark:to-indigo-400 bg-clip-text text-transparent select-none">
          404
        </h1>

        <h2 className="mt-3 text-xl sm:text-2xl font-bold text-slate-900 dark:text-white tracking-tight">
          We couldn&apos;t find that page
        </h2>

        <p className="mt-2.5 text-sm text-slate-500 dark:text-slate-400 max-w-md mx-auto leading-relaxed">
          The link you followed may be outdated, moved, or mistyped.
        </p>

        {location.pathname && (
          <div className="mt-5 inline-block max-w-full px-3.5 py-1.5 rounded-xl bg-slate-100 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs font-mono text-slate-600 dark:text-slate-300 truncate">
            {location.pathname}
          </div>
        )}

        <div className="mt-8 flex flex-col sm:flex-row items-center justify-center gap-3">
          <button
            type="button"
            onClick={() => window.history.back()}
            className="w-full sm:w-auto inline-flex items-center justify-center gap-2 px-5 py-2.5 rounded-xl border border-slate-200 dark:border-slate-700 text-xs sm:text-sm font-semibold text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 transition-colors"
          >
            <ArrowLeft className="w-4 h-4" />
            <span>Go Back</span>
          </button>

          <Link
            to={dashboardPath}
            className="w-full sm:w-auto inline-flex items-center justify-center gap-2 px-5 py-2.5 rounded-xl bg-blue-600 hover:bg-blue-500 text-white text-xs sm:text-sm font-semibold shadow-sm transition-colors"
          >
            <Home className="w-4 h-4" />
            <span>Back to Dashboard</span>
          </Link>
        </div>
      </motion.div>
    </div>
  );
};

export default NotFoundPage;
