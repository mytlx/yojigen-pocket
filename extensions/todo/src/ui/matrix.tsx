import { PanelLeft } from "lucide-preact";
import { open, type Priority } from "../core/model";
import { sortTasks, tasksIn, type Group } from "../core/views";
import { useEnv } from "../env";
import { QuickAdd } from "./quickadd";
import { Row } from "./row";

const QUADRANTS: { priority: Priority; title: string }[] = [
  { priority: 3, title: "重要且紧急" },
  { priority: 2, title: "重要不紧急" },
  { priority: 1, title: "不重要但紧急" },
  { priority: 0, title: "不重要不紧急" },
];

/** 四象限：按优先级分成四块，拖过去就是改优先级。 */
export function Matrix({ toggleSide }: { toggleSide: () => void }) {
  const env = useEnv();
  const tasks = sortTasks(tasksIn(env.state, "all", env.today).filter(open), "date");
  const groups: Group[] = QUADRANTS.map((q) => ({ key: `p${q.priority}`, title: q.title, tasks: tasks.filter((t) => t.priority === q.priority), drop: { priority: q.priority } }));
  return (
    <section class="td-main">
      <header class="td-head">
        <button type="button" class="td-icon" title="收起 / 展开侧栏" aria-label="收起或展开侧栏" onClick={toggleSide}><PanelLeft size={16} /></button>
        <h2>四象限</h2>
        <small>高、中、低、无优先级各占一格，拖动就能改</small>
      </header>
      <div class="td-matrix">
        {QUADRANTS.map((q, i) => (
          <div key={q.priority} class={`td-quad td-q${q.priority}`} data-drop={`prio:${q.priority}`} data-quad={q.priority}>
            <h3>{q.title} <small>{groups[i]!.tasks.length}</small></h3>
            <QuickAdd compact placeholder="添加任务" defaults={{ priority: q.priority }} />
            <div class="td-quad-body" data-scroll="">{groups[i]!.tasks.map((t) => <Row key={t.id} task={t} groups={groups} />)}</div>
          </div>
        ))}
      </div>
    </section>
  );
}
