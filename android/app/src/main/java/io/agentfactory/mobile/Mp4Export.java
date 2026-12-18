package io.agentfactory.mobile;

import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.media.MediaCodec;
import android.media.MediaExtractor;
import android.media.MediaFormat;
import android.media.MediaMuxer;
import android.net.Uri;
import android.os.Environment;
import android.os.ParcelFileDescriptor;
import android.provider.MediaStore;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.util.Arrays;
import java.util.UUID;

/** The P0 export is a lossless MP4 remux, not a transcode or a style edit. */
final class Mp4Export {
    private Mp4Export() {}

    static Uri save(Context context, Uri source) throws IOException {
        ContentResolver resolver = context.getContentResolver();
        ContentValues values = new ContentValues();
        values.put(MediaStore.Video.Media.DISPLAY_NAME, "AgentFactory-" + UUID.randomUUID() + ".mp4");
        values.put(MediaStore.Video.Media.RELATIVE_PATH, Environment.DIRECTORY_MOVIES + "/AgentFactory");
        values.put(MediaStore.Video.Media.MIME_TYPE, "video/mp4");
        values.put(MediaStore.Video.Media.IS_PENDING, 1);
        Uri out = resolver.insert(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, values);
        if (out == null) throw new IOException("无法创建导出文件");
        boolean published = false;
        try {
            try (ParcelFileDescriptor fd = resolver.openFileDescriptor(out, "rw")) {
                if (fd == null) throw new IOException("无法写入导出文件");
                remux(context, source, fd);
            }
            values.clear();
            values.put(MediaStore.Video.Media.IS_PENDING, 0);
            if (resolver.update(out, values, null, null) != 1) throw new IOException("无法发布导出文件");
            published = true;
            return out;
        } finally {
            if (!published) resolver.delete(out, null, null);
        }
    }

    private static void remux(Context context, Uri source, ParcelFileDescriptor fd) throws IOException {
        MediaExtractor input = new MediaExtractor();
        try {
            input.setDataSource(context, source, null);
            MediaMuxer output = new MediaMuxer(fd.getFileDescriptor(), MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4);
            try {
                int[] tracks = new int[input.getTrackCount()];
                Arrays.fill(tracks, -1);
                int rotation = 0;
                boolean video = false;
                for (int i = 0; i < tracks.length; i++) {
                    MediaFormat format = input.getTrackFormat(i);
                    String mime = format.getString(MediaFormat.KEY_MIME);
                    if (mime == null || !(mime.startsWith("video/") || mime.startsWith("audio/"))) continue;
                    if (mime.startsWith("video/")) {
                        video = true;
                        if (format.containsKey(MediaFormat.KEY_ROTATION)) rotation = format.getInteger(MediaFormat.KEY_ROTATION);
                    }
                    tracks[i] = output.addTrack(format);
                    input.selectTrack(i);
                }
                if (!video) throw new IOException("素材没有视频轨");
                output.setOrientationHint(rotation);
                output.start();
                ByteBuffer data = ByteBuffer.allocateDirect(256 * 1024);
                MediaCodec.BufferInfo sample = new MediaCodec.BufferInfo();
                while (input.getSampleTrackIndex() != -1) {
                    long size = input.getSampleSize();
                    if (size < 0 || size > 32 * 1024 * 1024L) throw new IOException("不支持的样本大小：" + size);
                    int flags = input.getSampleFlags();
                    if ((flags & (MediaExtractor.SAMPLE_FLAG_ENCRYPTED | MediaExtractor.SAMPLE_FLAG_PARTIAL_FRAME)) != 0)
                        throw new IOException("不支持加密或不完整的媒体样本");
                    if (size > data.capacity()) data = ByteBuffer.allocateDirect((int) size);
                    data.clear();
                    int bytes = input.readSampleData(data, 0);
                    if (bytes != size) throw new IOException("素材样本读取不完整");
                    sample.set(0, bytes, input.getSampleTime(),
                            (flags & MediaExtractor.SAMPLE_FLAG_SYNC) != 0 ? MediaCodec.BUFFER_FLAG_KEY_FRAME : 0);
                    output.writeSampleData(tracks[input.getSampleTrackIndex()], data, sample);
                    input.advance();
                }
                output.stop();
            } finally {
                output.release();
            }
        } finally {
            input.release();
        }
    }
}
