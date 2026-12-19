package io.agentfactory.mobile;

import android.content.Context;
import android.media.MediaCodec.BufferInfo;
import android.media.metrics.LogSessionId;
import android.view.Surface;

import androidx.annotation.Nullable;
import androidx.media3.common.Format;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.decoder.DecoderInputBuffer;
import androidx.media3.transformer.Codec;
import androidx.media3.transformer.DefaultDecoderFactory;
import androidx.media3.transformer.ExportException;

import java.nio.ByteBuffer;

/**
 * Bounded handoff from MediaCodec to the video graph.
 * Do not allow a second decoded frame to be released to the Surface while
 * the graph still owns the preceding frame. Media3's renderer consults
 * Codec.getMaxPendingFrameCount() before it registers and releases a frame.
 */
@UnstableApi
final class SerialVideoDecoderFactory implements Codec.DecoderFactory {
    private final Codec.DecoderFactory upstream;

    SerialVideoDecoderFactory(Context context) {
        upstream = new DefaultDecoderFactory.Builder(context.getApplicationContext()).build();
    }

    @Override public Codec createForAudioDecoding(Format format, @Nullable LogSessionId session)
            throws ExportException {
        return upstream.createForAudioDecoding(format, session);
    }

    @Override public Codec createForVideoDecoding(Format format, Surface surface, boolean toneMap,
                                                   @Nullable LogSessionId session) throws ExportException {
        return new SerialCodec(upstream.createForVideoDecoding(format, surface, toneMap, session));
    }

    private static final class SerialCodec implements Codec {
        private final Codec upstream;

        SerialCodec(Codec upstream) { this.upstream = upstream; }

        @Override public int getMaxPendingFrameCount() { return 1; }
        @Override public Format getConfigurationFormat() { return upstream.getConfigurationFormat(); }
        @Override public String getName() { return upstream.getName(); }
        @Override public Surface getInputSurface() { return upstream.getInputSurface(); }
        @Override public boolean maybeDequeueInputBuffer(DecoderInputBuffer input) throws ExportException {
            return upstream.maybeDequeueInputBuffer(input);
        }
        @Override public void queueInputBuffer(DecoderInputBuffer input) throws ExportException {
            upstream.queueInputBuffer(input);
        }
        @Override public void signalEndOfInputStream() throws ExportException { upstream.signalEndOfInputStream(); }
        @Override public Format getInputFormat() throws ExportException { return upstream.getInputFormat(); }
        @Override @Nullable public Format getOutputFormat() throws ExportException { return upstream.getOutputFormat(); }
        @Override @Nullable public ByteBuffer getOutputBuffer() throws ExportException { return upstream.getOutputBuffer(); }
        @Override @Nullable public BufferInfo getOutputBufferInfo() throws ExportException { return upstream.getOutputBufferInfo(); }
        @Override public void releaseOutputBuffer(boolean render) throws ExportException { upstream.releaseOutputBuffer(render); }
        @Override public void releaseOutputBuffer(long presentationTimeUs) throws ExportException {
            upstream.releaseOutputBuffer(presentationTimeUs);
        }
        @Override public boolean isEnded() { return upstream.isEnded(); }
        @Override public void release() { upstream.release(); }
    }
}
