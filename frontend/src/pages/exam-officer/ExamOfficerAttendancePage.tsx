import { useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { AlertCircle, BarChart3, CheckCircle, Clock, Search, ShieldCheck, Users, XCircle } from 'lucide-react';
import { useAuth } from '../../hooks/useAuth';
import {
  attendanceCatalog,
  attendanceDetail,
  attendanceEligibility,
  attendanceSessions,
  type AttendanceCourse,
  type AttendanceDetail,
} from '../../api/verified-attendance';
import Card from '../../components/ui/Card';
import Spinner from '../../components/ui/Spinner';
import Tabs from '../../components/ui/Tabs';
import SessionCard from '../../components/attendance/SessionCard';
import SessionDetail from '../../components/attendance/SessionDetail';

export default function ExamOfficerAttendancePage() {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const [selectedChoice, setSelectedChoice] = useState('');
  const [tab, setTab] = useState('eligibility');
  const [studentSearch, setStudentSearch] = useState('');
  const [eligibilityFilter, setEligibilityFilter] = useState<'all' | 'eligible' | 'ineligible'>('all');
  const [selectedSessionId, setSelectedSessionId] = useState<string | null>(null);

  const {
    data: catalogData,
    isLoading: loading,
    error: catalogError,
  } = useQuery({
    queryKey: ['eo-attendance', 'catalog', user?.id],
    queryFn: attendanceCatalog,
    staleTime: 60_000,
  });

  const courses: AttendanceCourse[] = catalogData?.courses ?? [];
  const choice =
    selectedChoice && courses.some((c) => `${c.id}:${c.semester_id}` === selectedChoice)
      ? selectedChoice
      : courses[0]
        ? `${courses[0].id}:${courses[0].semester_id}`
        : '';
  const course = courses.find((c) => `${c.id}:${c.semester_id}` === choice);

  const { data: sessions = [] } = useQuery({
    queryKey: ['eo-attendance', 'sessions', course?.id, course?.semester_id],
    queryFn: () => attendanceSessions(course!.id, course!.semester_id),
    enabled: !!course,
    staleTime: 30_000,
  });

  const { data: report } = useQuery({
    queryKey: ['eo-attendance', 'eligibility', course?.id, course?.semester_id],
    queryFn: () => attendanceEligibility(course!.id, course!.semester_id),
    enabled: !!course,
    staleTime: 30_000,
  });

  const { data: detail } = useQuery<AttendanceDetail>({
    queryKey: ['eo-attendance', 'session-detail', selectedSessionId],
    queryFn: () => attendanceDetail(selectedSessionId!),
    enabled: !!selectedSessionId,
    staleTime: 30_000,
  });

  const results = report?.results ?? [];
  const eligibleCount = results.filter((r) => r.decision === 'eligible').length;
  const ineligibleCount = results.filter((r) => r.decision !== 'eligible').length;
  const finalizedCount = sessions.filter((s) => s.status === 'finalized').length;
  const openCount = sessions.filter((s) => s.status === 'open').length;

  const filteredResults = useMemo(() => {
    const q = studentSearch.trim().toLowerCase();
    return results.filter((r: any) => {
      if (eligibilityFilter === 'eligible' && r.decision !== 'eligible') return false;
      if (eligibilityFilter === 'ineligible' && r.decision === 'eligible') return false;
      if (q) {
        const name = (r.student_name || r.name || '').toLowerCase();
        const matric = (r.matric_number || r.matric || '').toLowerCase();
        if (!name.includes(q) && !matric.includes(q)) return false;
      }
      return true;
    });
  }, [results, studentSearch, eligibilityFilter]);

  const tabDefs = [
    { id: 'eligibility', label: 'Exam Eligibility', badge: results.length || undefined },
    { id: 'sessions', label: 'Attendance Sessions', badge: sessions.length || undefined },
  ];

  if (loading) {
    return (
      <div className="flex items-center justify-center min-h-[360px]">
        <Spinner size="lg" />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold text-slate-900 dark:text-white tracking-tight flex items-center gap-2">
          <ShieldCheck className="w-6 h-6 text-blue-600" />
          Exam Attendance &amp; Eligibility
        </h1>
        <p className="text-sm text-slate-500 dark:text-slate-400 mt-1">
          Monitor course attendance thresholds and verify student exam eligibility across departmental courses.
        </p>
      </div>

      {catalogError && (
        <div className="flex items-center gap-2 p-3 rounded-xl bg-rose-500/10 text-rose-600 dark:text-rose-400 text-sm">
          <AlertCircle className="w-4 h-4 shrink-0" />
          Could not load department attendance catalog.
        </div>
      )}

      {courses.length > 0 && (
        <select
          className="w-full rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-[#0f172a]/80 p-3 text-sm font-medium text-slate-900 dark:text-white shadow-sm focus:outline-none focus:ring-2 focus:ring-blue-500"
          value={choice}
          onChange={(e) => {
            setSelectedChoice(e.target.value);
            setSelectedSessionId(null);
          }}
        >
          {courses.map((c) => (
            <option key={`${c.id}:${c.semester_id}`} value={`${c.id}:${c.semester_id}`}>
              {c.code} — {c.title} · {c.academic_year} {c.semester}
            </option>
          ))}
        </select>
      )}

      {/* Summary Stats */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
        <div className="p-4 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800">
          <div className="flex items-center justify-between text-xs text-slate-500 dark:text-slate-400 font-semibold">
            <span>Eligible</span>
            <CheckCircle className="w-4 h-4 text-emerald-500" />
          </div>
          <p className="text-2xl font-bold text-emerald-600 dark:text-emerald-400 mt-2">{eligibleCount}</p>
        </div>

        <div className="p-4 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800">
          <div className="flex items-center justify-between text-xs text-slate-500 dark:text-slate-400 font-semibold">
            <span>Ineligible (&lt;75%)</span>
            <XCircle className="w-4 h-4 text-rose-500" />
          </div>
          <p className="text-2xl font-bold text-rose-600 dark:text-rose-400 mt-2">{ineligibleCount}</p>
        </div>

        <div className="p-4 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800">
          <div className="flex items-center justify-between text-xs text-slate-500 dark:text-slate-400 font-semibold">
            <span>Finalized Sessions</span>
            <BarChart3 className="w-4 h-4 text-blue-500" />
          </div>
          <p className="text-2xl font-bold text-slate-900 dark:text-white mt-2">{finalizedCount}</p>
        </div>

        <div className="p-4 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800">
          <div className="flex items-center justify-between text-xs text-slate-500 dark:text-slate-400 font-semibold">
            <span>Open Sessions</span>
            <Clock className="w-4 h-4 text-amber-500" />
          </div>
          <p className="text-2xl font-bold text-slate-900 dark:text-white mt-2">{openCount}</p>
        </div>
      </div>

      <Tabs tabs={tabDefs} activeTab={tab} onChange={setTab} />

      {tab === 'eligibility' && (
        <div className="rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 overflow-hidden">
          <div className="p-4 border-b border-slate-200 dark:border-slate-800 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div className="relative flex-1 max-w-sm">
              <Search className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
              <input
                type="text"
                placeholder="Search student or matric number..."
                value={studentSearch}
                onChange={(e) => setStudentSearch(e.target.value)}
                className="w-full pl-9 pr-3 py-2 rounded-xl text-xs bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
              />
            </div>

            <div className="flex items-center gap-2">
              {(['all', 'eligible', 'ineligible'] as const).map((f) => (
                <button
                  key={f}
                  type="button"
                  onClick={() => setEligibilityFilter(f)}
                  className={`px-3 py-1.5 rounded-lg text-xs font-semibold capitalize transition-colors ${
                    eligibilityFilter === f
                      ? 'bg-blue-600 text-white'
                      : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300'
                  }`}
                >
                  {f}
                </button>
              ))}
            </div>
          </div>

          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-xs sm:text-sm">
              <thead>
                <tr className="border-b border-slate-200 dark:border-slate-800 text-[11px] font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400">
                  <th className="py-3 px-5">Student</th>
                  <th className="py-3 px-4">Attended</th>
                  <th className="py-3 px-4">Rate</th>
                  <th className="py-3 px-5 text-right">Exam Status</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800/60">
                {filteredResults.length === 0 ? (
                  <tr>
                    <td colSpan={4} className="py-10 text-center text-slate-500 dark:text-slate-400 text-xs">
                      <Users className="w-6 h-6 mx-auto mb-2 opacity-40" />
                      No eligibility records found for this course.
                    </td>
                  </tr>
                ) : (
                  filteredResults.map((r: any, idx: number) => {
                    const pct = Math.round(Number(r.percentage ?? r.attendance_rate ?? 0));
                    const isEligible = r.decision === 'eligible';
                    return (
                      <tr
                        key={r.student_id || r.user_id || idx}
                        className="hover:bg-slate-50/50 dark:hover:bg-slate-800/20"
                      >
                        <td className="py-3 px-5">
                          <p className="font-semibold text-slate-900 dark:text-white">
                            {r.student_name || r.name || 'Student'}
                          </p>
                          <p className="text-[11px] text-slate-500">{r.matric_number || r.matric || '—'}</p>
                        </td>
                        <td className="py-3 px-4 text-slate-700 dark:text-slate-300">
                          {r.attended_count ?? r.present ?? 0} / {r.total_sessions ?? r.total ?? 0}
                        </td>
                        <td className="py-3 px-4 font-semibold">{pct}%</td>
                        <td className="py-3 px-5 text-right">
                          <span
                            className={`inline-flex items-center px-2.5 py-0.5 rounded-full text-[11px] font-semibold ${
                              isEligible
                                ? 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-400'
                                : 'bg-rose-500/15 text-rose-600 dark:text-rose-400'
                            }`}
                          >
                            {isEligible ? 'Eligible' : 'Ineligible'}
                          </span>
                        </td>
                      </tr>
                    );
                  })
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {tab === 'sessions' && (
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
          <div className="lg:col-span-5 space-y-2">
            {sessions.length === 0 ? (
              <Card>
                <div className="p-6 text-center text-xs text-slate-500 dark:text-slate-400">
                  No attendance sessions recorded for this course yet.
                </div>
              </Card>
            ) : (
              sessions.map((s) => (
                <SessionCard
                  key={s.id}
                  session={s}
                  active={selectedSessionId === s.id}
                  onClick={() => setSelectedSessionId(s.id)}
                />
              ))
            )}
          </div>

          <div className="lg:col-span-7">
            {detail ? (
              <SessionDetail
                detail={detail}
                currentUserId={user?.id || ''}
                onRefresh={() => void queryClient.invalidateQueries({ queryKey: ['eo-attendance'] })}
                role="admin"
              />
            ) : (
              <Card>
                <div className="p-10 text-center text-xs text-slate-500 dark:text-slate-400">
                  Select an attendance session on the left to inspect check-ins and verification status.
                </div>
              </Card>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
