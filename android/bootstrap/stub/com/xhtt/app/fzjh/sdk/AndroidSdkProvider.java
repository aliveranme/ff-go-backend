package com.xhtt.app.fzjh.sdk;

public final class AndroidSdkProvider {
    public static native void setAppActivityLifeCycle(AppActivityLifeCycle lifecycle);
    public static native void setPayInstance(MultPayInterface payments);
    public static native String getIdfv();
    public static native void Purchase_CallFunc(String status);
}
