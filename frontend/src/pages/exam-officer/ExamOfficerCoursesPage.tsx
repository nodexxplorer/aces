import React, { useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { BookOpen, Loader2, Plus, Search, Trash2, UserCheck, X } from 'lucide-react';
import { useNotification } from '../../hooks/useNotification';
import { getErrorMessage } from '../../utils/errors';
import { createCourse, deleteCourse, getCourses } from '../../api/courses';
import {
  assignCourseToLecturer,
  listLecturerAssignments,
  listLecturers,
  removeCourseAssignment,
  type LecturerAssignment,
  type LecturerProfile,
} from '../../api/lecturers';
import { getSessions } from '../../api/sessions';
import type { AcademicSession, Course } from '../../types';

interface Props {
  defaultTab?: 'courses' | 'assign';
}

export default function ExamOfficerCoursesPage({ defaultTab = 'courses' }: Props) {
  const { success, error: notifyError } = useNotification();
  const queryClient = useQueryClient();

  const [activeTab, setActiveTab] = useState<'courses' | 'assign'>(defaultTab);
  const [search, setSearch] = useState('');
  const [levelFilter, setLevelFilter] = useState('all');
  const [semesterFilter, setSemesterFilter] = useState('all');

  // Create Course modal
  const [createOpen, setCreateOpen] = useState(false);
  const [creating, setCreating] = useState(false);
  const [newCourse, setNewCourse] = useState({
    code: '',
    title: '',
    creditUnits: 3,
    level: '100',
    semester: 'first',
    subcategory: 'core',
  });

  // Assign Course modal / state
  const [selectedLecturer, setSelectedLecturer] = useState<LecturerProfile | null>(null);
  const [assignments, setAssignments] = useState<LecturerAssignment[]>([]);
  const [loadingAssignments, setLoadingAssignments] = useState(false);
  const [assignCourseId, setAssignCourseId] = useState('');
  const [assignSessionId, setAssignSessionId] = useState('');
  const [assignSemester, setAssignSemester] = useState('first');
  const [assigning, setAssigning] = useState(false);

  const { data, isLoading } = useQuery({
    queryKey: ['eo-courses-and-lecturers'],
    queryFn: async () => {
      const [crsRes, lctRes, sessRes] = await Promise.allSettled([
        getCourses({ page: 1, perPage: 200 }),
        listLecturers(),
        getSessions({ page: 1, perPage: 50 }),
      ]);
      const courses: Course[] = crsRes.status === 'fulfilled' && Array.isArray(crsRes.value) ? crsRes.value : [];
      const lecturers: LecturerProfile[] =
        lctRes.status === 'fulfilled' && Array.isArray(lctRes.value) ? lctRes.value : [];
      const sessions: AcademicSession[] =
        sessRes.status === 'fulfilled' && Array.isArray(sessRes.value) ? sessRes.value : [];

      if (sessions.length > 0 && !assignSessionId) {
        const active = sessions.find((s: any) => s.is_active || s.isActive) || sessions[0];
        setAssignSessionId(active.id);
      }
      return { courses, lecturers, sessions };
    },
    staleTime: 60_000,
  });

  const courses = data?.courses ?? [];
  const lecturers = data?.lecturers ?? [];
  const sessions = data?.sessions ?? [];

  const filteredCourses = useMemo(() => {
    const q = search.trim().toLowerCase();
    return courses.filter((c) => {
      if (levelFilter !== 'all' && String(c.level) !== levelFilter) return false;
      if (semesterFilter !== 'all' && (c.semester || '').toLowerCase() !== semesterFilter) return false;
      if (q) {
        if (!c.code.toLowerCase().includes(q) && !c.title.toLowerCase().includes(q)) return false;
      }
      return true;
    });
  }, [courses, search, levelFilter, semesterFilter]);

  const filteredLecturers = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return lecturers;
    return lecturers.filter(
      (l) =>
        (l.full_name || '').toLowerCase().includes(q) ||
        (l.email || '').toLowerCase().includes(q) ||
        (l.staff_id || '').toLowerCase().includes(q),
    );
  }, [lecturers, search]);

  const handleCreateCourse = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      setCreating(true);
      await createCourse({
        code: newCourse.code.trim().toUpperCase(),
        title: newCourse.title.trim(),
        unit: Number(newCourse.creditUnits),
        level: Number(newCourse.level),
        semester: newCourse.semester,
        course_type: newCourse.subcategory,
      });
      success('Course Created', `${newCourse.code.toUpperCase()} has been added to the department.`);
      setCreateOpen(false);
      setNewCourse({ code: '', title: '', creditUnits: 3, level: '100', semester: 'first', subcategory: 'core' });
      await queryClient.invalidateQueries({ queryKey: ['eo-courses-and-lecturers'] });
    } catch (err) {
      notifyError('Create Failed', getErrorMessage(err, 'Could not create course'));
    } finally {
      setCreating(false);
    }
  };

  const handleDeleteCourse = async (course: Course) => {
    if (!window.confirm(`Delete course ${course.code} — ${course.title}?`)) return;
    try {
      await deleteCourse(course.id);
      success('Course Deleted', `${course.code} was removed.`);
      await queryClient.invalidateQueries({ queryKey: ['eo-courses-and-lecturers'] });
    } catch (err) {
      notifyError('Delete Failed', getErrorMessage(err, 'Could not delete course'));
    }
  };

  const openLecturerAssignments = async (lecturer: LecturerProfile) => {
    setSelectedLecturer(lecturer);
    setLoadingAssignments(true);
    try {
      const list = await listLecturerAssignments(lecturer.user_id);
      setAssignments(Array.isArray(list) ? list : []);
    } catch {
      setAssignments([]);
    } finally {
      setLoadingAssignments(false);
    }
  };

  const handleAssignCourse = async () => {
    if (!selectedLecturer || !assignCourseId) return;
    try {
      setAssigning(true);
      await assignCourseToLecturer(selectedLecturer.user_id, assignCourseId, true);
      success('Course Assigned', `Assigned course to ${selectedLecturer.full_name}.`);
      setAssignCourseId('');
      const updated = await listLecturerAssignments(selectedLecturer.user_id);
      setAssignments(Array.isArray(updated) ? updated : []);
      await queryClient.invalidateQueries({ queryKey: ['eo-courses-and-lecturers'] });
    } catch (err) {
      notifyError('Assignment Failed', getErrorMessage(err, 'Could not assign course to lecturer'));
    } finally {
      setAssigning(false);
    }
  };

  const handleRemoveAssignment = async (assignmentId: string) => {
    if (!selectedLecturer) return;
    try {
      await removeCourseAssignment(assignmentId);
      setAssignments((prev) => prev.filter((a) => a.id !== assignmentId));
      success('Assignment Removed', 'Lecturer course assignment removed.');
    } catch (err) {
      notifyError('Remove Failed', getErrorMessage(err, 'Could not remove assignment'));
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold text-slate-900 dark:text-white tracking-tight flex items-center gap-2">
            <BookOpen className="w-6 h-6 text-blue-600" />
            Department Courses &amp; Assignments
          </h1>
          <p className="text-sm text-slate-500 dark:text-slate-400 mt-1">
            Manage departmental courses and assign lecturers for each academic session and semester.
          </p>
        </div>

        <button
          type="button"
          onClick={() => setCreateOpen(true)}
          className="inline-flex items-center gap-2 px-4 py-2.5 rounded-xl bg-blue-600 hover:bg-blue-500 text-white text-xs font-semibold shadow-sm transition-colors self-start"
        >
          <Plus className="w-4 h-4" />
          <span>Add Course</span>
        </button>
      </div>

      {/* Tabs + Search */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div className="inline-flex rounded-xl bg-slate-100 dark:bg-slate-900 p-1 border border-slate-200 dark:border-slate-800 self-start">
          <button
            type="button"
            onClick={() => setActiveTab('courses')}
            className={`px-4 py-1.5 rounded-lg text-xs font-semibold transition-colors ${
              activeTab === 'courses'
                ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-xs'
                : 'text-slate-500 dark:text-slate-400'
            }`}
          >
            Courses ({courses.length})
          </button>
          <button
            type="button"
            onClick={() => setActiveTab('assign')}
            className={`px-4 py-1.5 rounded-lg text-xs font-semibold transition-colors ${
              activeTab === 'assign'
                ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-xs'
                : 'text-slate-500 dark:text-slate-400'
            }`}
          >
            Assign Courses ({lecturers.length} Lecturers)
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
            <input
              type="text"
              placeholder={activeTab === 'courses' ? 'Search code or title...' : 'Search lecturer...'}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="pl-9 pr-3 py-2 rounded-xl text-xs bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
            />
          </div>

          {activeTab === 'courses' && (
            <>
              <select
                value={levelFilter}
                onChange={(e) => setLevelFilter(e.target.value)}
                className="px-3 py-2 rounded-xl text-xs bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300"
              >
                <option value="all">All levels</option>
                <option value="100">100L</option>
                <option value="200">200L</option>
                <option value="300">300L</option>
                <option value="400">400L</option>
                <option value="500">500L</option>
              </select>
              <select
                value={semesterFilter}
                onChange={(e) => setSemesterFilter(e.target.value)}
                className="px-3 py-2 rounded-xl text-xs bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300"
              >
                <option value="all">All semesters</option>
                <option value="first">First</option>
                <option value="second">Second</option>
              </select>
            </>
          )}
        </div>
      </div>

      {isLoading ? (
        <div className="flex items-center justify-center py-16">
          <Loader2 className="w-6 h-6 animate-spin text-blue-500" />
        </div>
      ) : activeTab === 'courses' ? (
        <div className="rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-xs sm:text-sm">
              <thead>
                <tr className="border-b border-slate-200 dark:border-slate-800 text-[11px] font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400">
                  <th className="py-3 px-5">Course</th>
                  <th className="py-3 px-4">Level</th>
                  <th className="py-3 px-4">Semester</th>
                  <th className="py-3 px-4">Units</th>
                  <th className="py-3 px-5 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800/60">
                {filteredCourses.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="py-10 text-center text-xs text-slate-500 dark:text-slate-400">
                      No courses found.
                    </td>
                  </tr>
                ) : (
                  filteredCourses.map((c) => (
                    <tr key={c.id} className="hover:bg-slate-50/50 dark:hover:bg-slate-800/20">
                      <td className="py-3 px-5">
                        <p className="font-bold text-slate-900 dark:text-white">{c.code}</p>
                        <p className="text-xs text-slate-500 dark:text-slate-400">{c.title}</p>
                      </td>
                      <td className="py-3 px-4">{c.level}L</td>
                      <td className="py-3 px-4 capitalize">{c.semester}</td>
                      <td className="py-3 px-4">{c.creditUnits ?? (c as any).credit_units ?? 0}</td>
                      <td className="py-3 px-5 text-right">
                        <div className="inline-flex items-center gap-2">
                          <button
                            type="button"
                            onClick={() => {
                              setAssignCourseId(c.id);
                              setActiveTab('assign');
                            }}
                            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-blue-500/10 text-blue-600 dark:text-blue-400 text-xs font-semibold hover:bg-blue-500/20"
                          >
                            <UserCheck className="w-3.5 h-3.5" /> Assign
                          </button>
                          <button
                            type="button"
                            onClick={() => handleDeleteCourse(c)}
                            className="p-1.5 rounded-lg text-slate-400 hover:text-rose-500 hover:bg-rose-500/10"
                            title="Delete course"
                          >
                            <Trash2 className="w-4 h-4" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
          {/* Lecturers List */}
          <div className="lg:col-span-5 space-y-2">
            {filteredLecturers.length === 0 ? (
              <div className="p-8 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 text-center text-xs text-slate-500">
                No lecturers found.
              </div>
            ) : (
              filteredLecturers.map((l) => {
                const isSelected = selectedLecturer?.user_id === l.user_id;
                return (
                  <button
                    key={l.user_id}
                    type="button"
                    onClick={() => openLecturerAssignments(l)}
                    className={`w-full text-left p-4 rounded-2xl border transition-all ${
                      isSelected
                        ? 'bg-blue-600/10 border-blue-500/60'
                        : 'bg-white dark:bg-[#0f172a]/60 border-slate-200 dark:border-slate-800 hover:border-blue-500/30'
                    }`}
                  >
                    <p className="font-bold text-sm text-slate-900 dark:text-white">{l.full_name}</p>
                    <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
                      {l.email} · {l.staff_id || 'Staff'}
                    </p>
                  </button>
                );
              })
            )}
          </div>

          {/* Assignment Panel */}
          <div className="lg:col-span-7">
            {!selectedLecturer ? (
              <div className="p-10 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 text-center text-xs text-slate-500 dark:text-slate-400">
                Select a lecturer on the left to view or assign their courses.
              </div>
            ) : (
              <div className="p-6 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 space-y-5">
                <div>
                  <h2 className="text-base font-bold text-slate-900 dark:text-white">{selectedLecturer.full_name}</h2>
                  <p className="text-xs text-slate-500 dark:text-slate-400">{selectedLecturer.email}</p>
                </div>

                {/* Assign Form */}
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 p-4 rounded-xl bg-slate-50 dark:bg-slate-900/70 border border-slate-200 dark:border-slate-800">
                  <select
                    value={assignCourseId}
                    onChange={(e) => setAssignCourseId(e.target.value)}
                    className="sm:col-span-3 px-3 py-2 rounded-xl text-xs bg-white dark:bg-slate-950 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                  >
                    <option value="">Select course to assign...</option>
                    {courses.map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.code} — {c.title} ({c.level}L)
                      </option>
                    ))}
                  </select>

                  <select
                    value={assignSessionId}
                    onChange={(e) => setAssignSessionId(e.target.value)}
                    className="px-3 py-2 rounded-xl text-xs bg-white dark:bg-slate-950 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                  >
                    {sessions.map((s: any) => (
                      <option key={s.id} value={s.id}>
                        {s.name}
                      </option>
                    ))}
                  </select>

                  <select
                    value={assignSemester}
                    onChange={(e) => setAssignSemester(e.target.value)}
                    className="px-3 py-2 rounded-xl text-xs bg-white dark:bg-slate-950 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                  >
                    <option value="first">First Semester</option>
                    <option value="second">Second Semester</option>
                  </select>

                  <button
                    type="button"
                    disabled={!assignCourseId || !assignSessionId || assigning}
                    onClick={handleAssignCourse}
                    className="inline-flex items-center justify-center gap-1.5 px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-500 text-white text-xs font-semibold disabled:opacity-50"
                  >
                    {assigning && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                    <span>Assign Course</span>
                  </button>
                </div>

                {/* Current Assignments */}
                <div className="space-y-2">
                  <h3 className="text-xs font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400">
                    Assigned Courses
                  </h3>
                  {loadingAssignments ? (
                    <div className="py-6 flex justify-center">
                      <Loader2 className="w-5 h-5 animate-spin text-blue-500" />
                    </div>
                  ) : assignments.length === 0 ? (
                    <p className="text-xs text-slate-500 dark:text-slate-400 py-4">No courses assigned yet.</p>
                  ) : (
                    assignments.map((a) => (
                      <div
                        key={a.id}
                        className="flex items-center justify-between p-3 rounded-xl border border-slate-200 dark:border-slate-800"
                      >
                        <div>
                          <p className="text-xs font-bold text-slate-900 dark:text-white">
                            {a.course_code} — {a.course_title}
                          </p>
                          <p className="text-[11px] text-slate-500 capitalize">
                            {a.level}L · {a.semester} semester
                          </p>
                        </div>
                        <button
                          type="button"
                          onClick={() => handleRemoveAssignment(a.id)}
                          className="p-1.5 rounded-lg text-slate-400 hover:text-rose-500 hover:bg-rose-500/10"
                          title="Remove assignment"
                        >
                          <Trash2 className="w-4 h-4" />
                        </button>
                      </div>
                    ))
                  )}
                </div>
              </div>
            )}
          </div>
        </div>
      )}

      {/* Create Course Modal */}
      {createOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-xs p-4">
          <form
            onSubmit={handleCreateCourse}
            className="w-full max-w-md rounded-2xl bg-white dark:bg-[#0f172a] border border-slate-200 dark:border-slate-800 p-6 space-y-4 shadow-xl"
          >
            <div className="flex items-center justify-between">
              <h3 className="text-base font-bold text-slate-900 dark:text-white">Add Department Course</h3>
              <button
                type="button"
                onClick={() => setCreateOpen(false)}
                className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="space-y-3">
              <input
                type="text"
                required
                placeholder="Course Code (e.g. CPE 301)"
                value={newCourse.code}
                onChange={(e) => setNewCourse({ ...newCourse, code: e.target.value })}
                className="w-full px-3 py-2 rounded-xl text-xs bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
              />
              <input
                type="text"
                required
                placeholder="Course Title"
                value={newCourse.title}
                onChange={(e) => setNewCourse({ ...newCourse, title: e.target.value })}
                className="w-full px-3 py-2 rounded-xl text-xs bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
              />
              <div className="grid grid-cols-3 gap-2">
                <input
                  type="number"
                  min={1}
                  max={10}
                  value={newCourse.creditUnits}
                  onChange={(e) => setNewCourse({ ...newCourse, creditUnits: Number(e.target.value) })}
                  className="px-3 py-2 rounded-xl text-xs bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                />
                <select
                  value={newCourse.level}
                  onChange={(e) => setNewCourse({ ...newCourse, level: e.target.value })}
                  className="px-3 py-2 rounded-xl text-xs bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                >
                  <option value="100">100L</option>
                  <option value="200">200L</option>
                  <option value="300">300L</option>
                  <option value="400">400L</option>
                  <option value="500">500L</option>
                </select>
                <select
                  value={newCourse.semester}
                  onChange={(e) => setNewCourse({ ...newCourse, semester: e.target.value })}
                  className="px-3 py-2 rounded-xl text-xs bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                >
                  <option value="first">First</option>
                  <option value="second">Second</option>
                </select>
              </div>
            </div>

            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setCreateOpen(false)}
                className="px-4 py-2 rounded-xl text-xs font-semibold text-slate-500 hover:bg-slate-100 dark:hover:bg-slate-800"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={creating}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-500 text-white text-xs font-semibold"
              >
                {creating && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                <span>Create Course</span>
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
