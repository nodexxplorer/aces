import { Link } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import {
  FileSignature,
  BookOpen,
  UserCheck,
  CheckSquare,
  Users,
  CheckCircle2,
  AlertCircle,
  ArrowUpRight,
  Loader2,
} from 'lucide-react';
import { useAuth } from '../../hooks/useAuth';
import { useAuthStore } from '../../stores/authStore';
import { tenantPath } from '../../config/departmentAdminPaths';
import { listCRFSignatureAssets, listAllCRFHistory } from '../../api/crf-signing';
import { getCourses } from '../../api/courses';
import { attendanceCatalog } from '../../api/verified-attendance';

export default function ExamOfficerDashboard() {
  const { user } = useAuth();
  const urlCode = useAuthStore((s) => s.user?.tenant?.urlCode);
  const eoPath = (path: string) => tenantPath(urlCode, path);

  const { data, isLoading } = useQuery({
    queryKey: ['exam-officer-dashboard'],
    queryFn: async () => {
      const [assetsRes, historyRes, coursesRes, attendanceRes] = await Promise.allSettled([
        listCRFSignatureAssets(),
        listAllCRFHistory(),
        getCourses({ page: 1, perPage: 100 }),
        attendanceCatalog(),
      ]);

      const assets = assetsRes.status === 'fulfilled' && Array.isArray(assetsRes.value) ? assetsRes.value : [];
      const history = historyRes.status === 'fulfilled' && Array.isArray(historyRes.value) ? historyRes.value : [];
      const courses = coursesRes.status === 'fulfilled' && Array.isArray(coursesRes.value) ? coursesRes.value : [];
      const attendanceCourses =
        attendanceRes.status === 'fulfilled' && Array.isArray(attendanceRes.value?.courses)
          ? attendanceRes.value.courses
          : [];

      const hasExamOfficerSig = assets.some((a: any) => a.kind === 'exam_officer');
      const signedFormsCount = history.filter((h: any) => h.status === 'completed').length;

      return {
        hasExamOfficerSig,
        totalForms: history.length,
        signedFormsCount,
        totalCourses: courses.length,
        attendanceCoursesCount: attendanceCourses.length,
      };
    },
    staleTime: 30_000,
  });

  const stats = data ?? {
    hasExamOfficerSig: false,
    totalForms: 0,
    signedFormsCount: 0,
    totalCourses: 0,
    attendanceCoursesCount: 0,
  };

  const quickActions = [
    {
      title: 'Course Form Signature',
      description: 'Upload or replace the Exam Officer signature and review signed course forms.',
      to: eoPath('/eo/crf-signing'),
      icon: FileSignature,
      badge: stats.hasExamOfficerSig ? 'Configured' : 'Action needed',
      badgeOk: stats.hasExamOfficerSig,
    },
    {
      title: 'Courses',
      description: 'Browse departmental courses, manage course details, and oversee enrollments.',
      to: eoPath('/eo/courses'),
      icon: BookOpen,
    },
    {
      title: 'Assign Courses',
      description: 'Assign courses to lecturers for the active academic session and semester.',
      to: eoPath('/eo/assign-courses'),
      icon: UserCheck,
    },
    {
      title: 'Attendance Overview',
      description: 'Monitor verified attendance sessions, eligibility thresholds, and audit trails.',
      to: eoPath('/eo/attendance'),
      icon: CheckSquare,
    },
    {
      title: 'Connect',
      description: 'Collaborate with department staff, lecturers, and students.',
      to: '/connect',
      icon: Users,
    },
  ];

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold text-slate-900 dark:text-white tracking-tight">Exam Officer Dashboard</h1>
          <p className="text-sm text-slate-500 dark:text-slate-400 mt-1">
            Welcome back, {user?.firstName || user?.fullName || 'Exam Officer'}. Manage your course form signature,
            courses, lecturer assignments, and attendance overview.
          </p>
        </div>

        <Link
          to={eoPath('/eo/crf-signing')}
          className="inline-flex items-center gap-2 px-4 py-2.5 rounded-xl bg-blue-600 hover:bg-blue-500 text-white text-sm font-semibold shadow-sm transition-colors self-start sm:self-auto"
        >
          <FileSignature className="w-4 h-4" />
          <span>Manage CRF Signature</span>
        </Link>
      </div>

      {/* Summary Cards */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        <div className="p-5 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 shadow-sm">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold uppercase tracking-wider text-slate-500 dark:text-slate-400">
              CRF Signature
            </span>
            {isLoading ? (
              <Loader2 className="w-4 h-4 animate-spin text-slate-400" />
            ) : stats.hasExamOfficerSig ? (
              <CheckCircle2 className="w-5 h-5 text-emerald-500" />
            ) : (
              <AlertCircle className="w-5 h-5 text-amber-500" />
            )}
          </div>
          <p className="text-lg font-bold text-slate-900 dark:text-white mt-2">
            {isLoading ? 'Loading...' : stats.hasExamOfficerSig ? 'Configured' : 'Not uploaded'}
          </p>
          <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">Exam Officer signature on course forms</p>
        </div>

        <div className="p-5 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 shadow-sm">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold uppercase tracking-wider text-slate-500 dark:text-slate-400">
              Signed Forms
            </span>
            <FileSignature className="w-5 h-5 text-blue-500" />
          </div>
          <p className="text-2xl font-bold text-slate-900 dark:text-white mt-2">{stats.signedFormsCount}</p>
          <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">
            Out of {stats.totalForms} submitted course forms
          </p>
        </div>

        <div className="p-5 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 shadow-sm">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold uppercase tracking-wider text-slate-500 dark:text-slate-400">
              Department Courses
            </span>
            <BookOpen className="w-5 h-5 text-indigo-500" />
          </div>
          <p className="text-2xl font-bold text-slate-900 dark:text-white mt-2">{stats.totalCourses}</p>
          <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">Active & archived department courses</p>
        </div>

        <div className="p-5 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 shadow-sm">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold uppercase tracking-wider text-slate-500 dark:text-slate-400">
              Attendance Courses
            </span>
            <CheckSquare className="w-5 h-5 text-emerald-500" />
          </div>
          <p className="text-2xl font-bold text-slate-900 dark:text-white mt-2">{stats.attendanceCoursesCount}</p>
          <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">Tracked in verified attendance</p>
        </div>
      </div>

      {/* Quick Navigation Grid */}
      <div>
        <h2 className="text-sm font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400 mb-3">
          Quick Access
        </h2>
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
          {quickActions.map((item) => {
            const Icon = item.icon;
            return (
              <Link
                key={item.title}
                to={item.to}
                className="group p-5 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 hover:border-blue-500/50 dark:hover:border-blue-500/40 shadow-sm transition-all flex flex-col justify-between"
              >
                <div>
                  <div className="flex items-start justify-between gap-2">
                    <div className="w-10 h-10 rounded-xl bg-blue-500/10 text-blue-600 dark:text-blue-400 flex items-center justify-center">
                      <Icon className="w-5 h-5" />
                    </div>
                    {item.badge && (
                      <span
                        className={`px-2.5 py-0.5 rounded-full text-[11px] font-semibold ${
                          item.badgeOk
                            ? 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-400'
                            : 'bg-amber-500/15 text-amber-600 dark:text-amber-400'
                        }`}
                      >
                        {item.badge}
                      </span>
                    )}
                  </div>
                  <h3 className="text-base font-bold text-slate-900 dark:text-white mt-4 flex items-center gap-1.5">
                    <span>{item.title}</span>
                    <ArrowUpRight className="w-4 h-4 opacity-0 group-hover:opacity-100 transition-opacity text-blue-500" />
                  </h3>
                  <p className="text-xs text-slate-500 dark:text-slate-400 mt-1 leading-relaxed">{item.description}</p>
                </div>
              </Link>
            );
          })}
        </div>
      </div>
    </div>
  );
}
