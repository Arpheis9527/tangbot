package gg.tangbot.mobile;

/** 把 Go 编成的 libtangbot.so 加载进本进程（JNI），不再靠执行外部程序。 */
public final class Native {
    static {
        System.loadLibrary("tangbot");
    }

    private Native() {}

    /** 后台启动本地引擎；结果写到 filesDir/engine.txt（"端口 token"）。 */
    public static native void start(String filesDir);
}
