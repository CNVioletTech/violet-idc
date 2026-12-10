import process from 'node:process';
import { fileURLToPath } from 'node:url';

import { defineConfig } from '@vben/vite-config';

import ElementPlus from 'unplugin-element-plus/vite';

import { editionStrip } from './edition-strip';

/**
 * 本地开发时接口转给哪个后端。默认本机开发用的 3002；
 * 想直接连一套已经在跑的环境（比如本机的 3250 验证环境）看界面，起开发服务时设
 * SMART_DEV_API=http://localhost:3250，那套环境本身不用动。
 */
const DEV_BACKEND = process.env.SMART_DEV_API || 'http://localhost:3002';

/**
 * 转发时把 Origin 改成什么。默认的 3002 用后端 CORS 白名单里的开发地址；
 * 连别的环境时改成那套环境自己的地址（对它来说就是同源请求）。
 */
const DEV_BACKEND_ORIGIN = process.env.SMART_DEV_API
  ? new URL(DEV_BACKEND).origin
  : 'http://localhost:3001';

export default defineConfig(async () => {
  return {
    application: {},
    vite: {
      resolve: {
        // 管理后台的页面是从旧控制台搬过来的，沿用它的 @/ 写法，指向 src/adm
        alias: { '@': fileURLToPath(new URL('src/adm', import.meta.url)) },
      },
      plugins: [
        ElementPlus({
          format: 'esm',
        }),
        // 社区版构建（VITE_SMART_EDITION=community）不打包商业版页面，见 edition-strip.ts
        editionStrip(process.env.VITE_SMART_EDITION),
      ],
      server: {
        proxy: {
          // 本地开发：转给本机的 smart 后端（与旧控制台的开发配置同一个端口）
          '/api': {
            changeOrigin: true,
            // 浏览器对同源的 POST 也会带 Origin，而 changeOrigin 只改 Host 不改 Origin。
            // 后端的 CORS 白名单里只有旧控制台的开发地址（APP_SECURITY_CORS_ALLOW_ORIGINS），
            // 不重写的话登录会被拒成 403「禁止访问」。经代理的请求对浏览器本来就是同源的，
            // 这里改 Origin 不影响安全判定。
            configure: (proxy) => {
              proxy.on('proxyReq', (proxyReq) => {
                if (proxyReq.getHeader('origin')) {
                  proxyReq.setHeader('origin', DEV_BACKEND_ORIGIN);
                }
              });
            },
            target: DEV_BACKEND,
            ws: true,
          },
          // 上传的图片（付款凭证、头像、工单图片）由后端在 /uploads/ 下直接提供。
          // 正式部署时控制台和后端同域；开发时不转过去，这些地址会落到控制台首页上。
          '/uploads': {
            changeOrigin: true,
            target: DEV_BACKEND,
          },
          // 官网的样式表和配图（/_sf/ 下）：访客选购页的页头页脚要用
          '/_sf': {
            changeOrigin: true,
            target: DEV_BACKEND,
          },
        },
      },
    },
  };
});
