import { resolveImageSource } from "../images/imageSource";

export function validateLocalImage(imagePath: string, timeoutMs = 10000): Promise<void> {
  return new Promise((resolve, reject) => {
    const image = new Image();
    const finish = (error?: Error) => {
      clearTimeout(timer);
      image.onload = null;
      image.onerror = null;
      if (error) { image.src = ""; reject(error); } else resolve();
    };
    const timer = setTimeout(() => finish(new Error("图片读取超时。请先把图片复制到电脑上的文件夹，再重新选择。")), timeoutMs);
    image.onload = () => image.naturalWidth > 0 && image.naturalHeight > 0
      ? finish() : finish(new Error("图片内容无法读取，请重新选择一张图片。"));
    image.onerror = () => finish(new Error("图片无法读取，可能已损坏或被移动。请重新选择一张 JPG、PNG 或 WebP 图片。"));
    image.src = resolveImageSource(imagePath);
  });
}
