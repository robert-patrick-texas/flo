/** The part of ECharts that the graph needs (P-03). It is a file of its own, so that no other page loads it. */
import { GraphChart } from 'echarts/charts';
import { init, use, type ECharts } from 'echarts/core';
import { CanvasRenderer } from 'echarts/renderers';

use([GraphChart, CanvasRenderer]);
export { init, type ECharts };
