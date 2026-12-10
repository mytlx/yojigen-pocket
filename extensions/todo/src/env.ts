import { createContext } from "preact";
import { useContext } from "preact/hooks";
import type { Day } from "./core/dates";
import type { State } from "./core/model";
import type { View } from "./core/views";

/** 各个面板都要用到的东西。 */
export interface Env {
  state: State;
  now: Date;
  today: Day;
  mac: boolean;
  view: View;
  go(view: View): void;
  /** 选中的任务，最后一个是当前的。 */
  selected: string[];
  /** 选中：单个、加选（⌘ 点击）、从当前的连到这个（Shift 点击）。 */
  select(id: string, how?: "one" | "toggle" | "range"): void;
  setSelected(ids: string[]): void;
  /** 打开详情并把光标放到标题上。 */
  edit(id: string): void;
  /** 底下冒出来的一句话；undo 为真时带「撤销」。 */
  snack(text: string, undo?: boolean): void;
}

export const EnvContext = createContext<Env>(null as unknown as Env);
export const useEnv = () => useContext(EnvContext);

/** 屏幕上任务的顺序，连选和上下键都按看到的来。 */
export const visibleTasks = () => [...document.querySelectorAll<HTMLElement>("[data-row]")].map((e) => e.dataset.row!);
