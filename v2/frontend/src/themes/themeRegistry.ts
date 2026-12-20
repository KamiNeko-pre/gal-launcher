import { lazy } from "react";
import type { ThemeId } from "../domain/types";

export interface ThemeDefinition {
  id: ThemeId;
  name: string;
  description: string;
  /** Bundled local Webfont + OS CJK font stack (zero external network dependency). */
  fontStack: string;
}

export const themePresets: readonly ThemeDefinition[] = [
  {
    id: "cinema",
    name: "Cinema",
    description: "电影感全屏剧照，雾蓝粉白光晕，衬线大字。",
    fontStack: '"Cinzel", "Inter", "Microsoft YaHei UI", "Microsoft YaHei", system-ui, sans-serif'
  },
  {
    id: "editorial",
    name: "Editorial",
    description: "杂志对开内页，刊头工具栏与翻页目录条，红色阅读按钮。",
    fontStack: '"Fraunces", "STZhongsong", "STSong", "SimSun", serif'
  },
  {
    id: "arcade",
    name: "Arcade",
    description: "游戏机整机外壳，控制柜、CRT 舞台与卡带槽。",
    fontStack: '"Press Start 2P", "VT323", "Space Grotesk", "Microsoft YaHei UI", monospace'
  },
  {
    id: "atelier",
    name: "Atelier",
    description: "视觉小说手账桌面，横向照片主卡、便签资料与相册条。",
    fontStack: '"Shippori Mincho", "Caveat", "STSong", "SimSun", "DM Mono", serif'
  },
  {
    id: "monolux",
    name: "Lumen Shelf",
    description: "明亮索引书架，目录墙、桌面主视觉与多列收藏书架。",
    fontStack: '"Cormorant Garamond", "Manrope", "JetBrains Mono", "STSong", "SimSun", serif'
  },
  {
    id: "aurora",
    name: "Aurora",
    description: "柔光宽幅剧照舞台，左右统计卡与续读列表，发光胶囊启动键。",
    fontStack: '"Instrument Serif", "Manrope", "STSong", "SimSun", serif'
  }
];

export const defaultTheme: ThemeDefinition = themePresets[0];

export function getThemeDefinition(themeId: ThemeId): ThemeDefinition {
  return themePresets.find((item) => item.id === themeId) ?? defaultTheme;
}

export const layouts = {
  cinema: lazy(() => import("./layouts/CinemaLayout").then((m) => ({ default: m.CinemaLayout }))),
  editorial: lazy(() => import("./layouts/EditorialLayout").then((m) => ({ default: m.EditorialLayout }))),
  arcade: lazy(() => import("./layouts/ArcadeLayout").then((m) => ({ default: m.ArcadeLayout }))),
  atelier: lazy(() => import("./layouts/AtelierLayout").then((m) => ({ default: m.AtelierLayout }))),
  aurora: lazy(() => import("./layouts/AuroraLayout").then((m) => ({ default: m.AuroraLayout }))),
  monolux: lazy(() => import("./layouts/MonoLuxLayout").then((m) => ({ default: m.MonoLuxLayout })))
} as const;

export function loadThemeAssets(theme: ThemeId): Promise<unknown> {
  switch (theme) {
    case "editorial":
      return import("./styles/editorial.css");
    case "arcade":
      return import("./styles/arcade.css");
    case "atelier":
      return import("./styles/atelier.css");
    case "aurora":
      return import("./styles/aurora.css");
    case "monolux":
      return import("./styles/monolux.css");
    default:
      return Promise.resolve();
  }
}
