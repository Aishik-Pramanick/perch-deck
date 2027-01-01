package local.pcdeck.tablet;

import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.util.concurrent.LinkedBlockingQueue;
import java.util.concurrent.TimeUnit;

/**
 * Tells the PC about touches without the browser in between, and hears when the tablet should vibrate. The
 * packets are described in cmd/perch/pad.go. There is no Android in here, so it can be tested anywhere.
 */
final class Cable implements Runnable {
    interface Ears { void buzz(int n); }

    private static final int QUIET_MS = 600; // say something at least this often

    private final int port;
    private final Ears ears;
    private final LinkedBlockingQueue<byte[]> out = new LinkedBlockingQueue<byte[]>(500);
    private volatile byte[] shape;
    private volatile Socket line;
    private volatile boolean on = true;
    volatile boolean up; // the PC listens

    Cable(int port, Ears ears) {
        this.port = port;
        this.ears = ears;
        Thread t = new Thread(this, "touches");
        t.setPriority(Thread.MAX_PRIORITY);
        t.start();
    }

    /** Where the touchpad is. The PC hears it again after each connection. */
    void shape(byte[] packet) {
        shape = packet;
        if (up) out.offer(packet);
    }

    void send(byte[] packet) { out.offer(packet); }

    void stop() {
        on = up = false;
        out.offer(new byte[0]); // wakes the writer
        Socket s = line;
        if (s != null) try { s.close(); } catch (Exception e) { }
    }

    @Override
    public void run() {
        while (on) {
            try { talk(); } catch (Exception e) { }
            up = false;
            if (on) try { Thread.sleep(250); } catch (InterruptedException e) { return; }
        }
    }

    private void talk() throws Exception {
        final Socket s = new Socket();
        line = s;
        try {
            s.setTcpNoDelay(true);
            s.connect(new InetSocketAddress("127.0.0.1", port), 1500);
            s.setSoTimeout(2000);
            OutputStream to = s.getOutputStream();
            to.write(("GET /touches HTTP/1.1\r\nHost: localhost:" + port + "\r\nX-PC-Deck: 1\r\nConnection: Upgrade\r\nUpgrade: perch\r\n\r\n").getBytes("US-ASCII"));
            if (!Line.greeted(s.getInputStream())) return;
            s.setSoTimeout(0);
            out.clear();
            byte[] first = shape;
            if (first != null) to.write(first);
            Thread hear = new Thread(new Runnable() {
                @Override public void run() { hear(s); }
            }, "touches back");
            hear.setPriority(Thread.MAX_PRIORITY);
            hear.start();
            up = true;
            ByteArrayOutputStream all = new ByteArrayOutputStream(512);
            while (on && !s.isClosed()) {
                byte[] b = out.poll(QUIET_MS, TimeUnit.MILLISECONDS);
                if (b == null) b = new byte[] { 'H' };
                all.reset();
                for (; b != null; b = out.poll()) all.write(b, 0, b.length);
                all.writeTo(to);
            }
        } finally {
            up = false;
            s.close();
        }
    }

    private void hear(Socket s) {
        try {
            DataInputStream in = new DataInputStream(s.getInputStream());
            while (on) {
                int what = in.readUnsignedByte(), n = in.readUnsignedByte();
                if (what == 'B') ears.buzz(n);
                else if (what == 'P') out.offer(new byte[] { 'P', (byte) n });
            }
        } catch (Exception e) {
        } finally {
            try { s.close(); } catch (Exception e) { }
        }
    }
}
