"""Process lock on a dedicated file. Closing the stream releases the lock."""
import os


def exclusive(stream, *, wait=False):
    if os.name != "nt":
        import fcntl
        fcntl.flock(stream, fcntl.LOCK_EX | (0 if wait else fcntl.LOCK_NB))
        return
    import errno
    import msvcrt
    stream.seek(0)
    try:
        msvcrt.locking(stream.fileno(), msvcrt.LK_LOCK if wait else msvcrt.LK_NBLCK, 1)
    except OSError as exc:
        if exc.errno != errno.EACCES:
            raise
        raise BlockingIOError from exc
