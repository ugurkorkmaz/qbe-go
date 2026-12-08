#include <stdio.h>
int main(void) {
    int n = 6;
    int a[n];
    for (int i = 0; i < n; i++) a[i] = i * i;
    int s = 0;
    for (int i = 0; i < n; i++) s += a[i];
    printf("%d\n", s);
    return 0;
}
